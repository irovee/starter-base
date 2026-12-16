package aws

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	secretstypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/google/uuid"
	basesecret "github.com/irovee/starter-base/secret"
)

type KeyGenerator interface {
	GenerateDataKey(context.Context, *kms.GenerateDataKeyInput, ...func(*kms.Options)) (*kms.GenerateDataKeyOutput, error)
}
type ManifestControllerAPI interface {
	SecretsManagerAPI
	PutSecretValue(context.Context, *secretsmanager.PutSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error)
	UpdateSecretVersionStage(context.Context, *secretsmanager.UpdateSecretVersionStageInput, ...func(*secretsmanager.Options)) (*secretsmanager.UpdateSecretVersionStageOutput, error)
}

type Controller struct {
	Secrets  ManifestControllerAPI
	KMS      KeyGenerator
	SecretID string
}

// Initialize creates generation one of an empty, pre-provisioned keyring
// manifest. It never returns or persists the plaintext data key. A
// deterministic client token makes concurrent initialization fail closed:
// Secrets Manager accepts exactly one value for a client token.
func (c Controller) Initialize(ctx context.Context, environment, purpose, kmsKeyARN string) (basesecret.KeyringManifest, error) {
	if c.Secrets == nil || c.KMS == nil || strings.TrimSpace(c.SecretID) == "" || strings.TrimSpace(environment) == "" || strings.TrimSpace(purpose) == "" || strings.TrimSpace(kmsKeyARN) == "" {
		return basesecret.KeyringManifest{}, basesecret.ErrUnavailable
	}
	current, err := c.Secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(c.SecretID), VersionStage: aws.String("AWSCURRENT")})
	if err == nil && current != nil && (current.SecretString != nil || current.SecretBinary != nil || current.VersionId != nil) {
		return basesecret.KeyringManifest{}, errors.New("keyring manifest is already initialized")
	}
	var notFound *secretstypes.ResourceNotFoundException
	if err != nil && !errors.As(err, &notFound) {
		return basesecret.KeyringManifest{}, fmt.Errorf("inspect keyring manifest: %w", err)
	}

	keyID := uuid.Must(uuid.NewV7()).String()
	generated, err := c.KMS.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(kmsKeyARN), KeySpec: kmstypes.DataKeySpecAes256, EncryptionContext: basesecret.KeyEncryptionContext(environment, purpose, keyID)})
	if err != nil || generated == nil || len(generated.CiphertextBlob) == 0 || len(generated.Plaintext) != 32 {
		return basesecret.KeyringManifest{}, basesecret.ErrInvalidKey
	}
	defer zeroBytes(generated.Plaintext)
	manifest := basesecret.KeyringManifest{
		SchemaVersion: 1,
		Generation:    1,
		Environment:   environment,
		Purpose:       purpose,
		KMSKeyARN:     kmsKeyARN,
		Keys: []basesecret.WrappedKeyVersion{{
			ID: keyID, State: basesecret.KeyActive,
			WrappedKey: base64.RawStdEncoding.EncodeToString(generated.CiphertextBlob),
			CreatedAt:  time.Now().UTC(), PromotedAt: time.Now().UTC(),
		}},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	token := sha256.Sum256([]byte("base.keyring.init.v1\x00" + c.SecretID))
	_, err = c.Secrets.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId: aws.String(c.SecretID), SecretString: aws.String(string(raw)),
		ClientRequestToken: aws.String(fmt.Sprintf("%x", token)), VersionStages: []string{"AWSCURRENT"},
	})
	if err != nil {
		return basesecret.KeyringManifest{}, fmt.Errorf("initialize keyring manifest: %w", err)
	}
	return manifest, nil
}

func (c Controller) Prepare(ctx context.Context) (basesecret.KeyringManifest, error) {
	manifest, currentVersion, err := c.current(ctx)
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	keyID := uuid.Must(uuid.NewV7()).String()
	generated, err := c.KMS.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(manifest.KMSKeyARN), KeySpec: kmstypes.DataKeySpecAes256, EncryptionContext: basesecret.KeyEncryptionContext(manifest.Environment, manifest.Purpose, keyID)})
	if err != nil || len(generated.CiphertextBlob) == 0 || len(generated.Plaintext) != 32 {
		return basesecret.KeyringManifest{}, basesecret.ErrInvalidKey
	}
	zeroBytes(generated.Plaintext)
	next, err := basesecret.PrepareCandidate(manifest, basesecret.GeneratedWrappedKey{ID: keyID, WrappedKey: generated.CiphertextBlob, CreatedAt: time.Now().UTC()})
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	return next, c.publish(ctx, next, currentVersion)
}
func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func (c Controller) Promote(ctx context.Context, candidateID string) (basesecret.KeyringManifest, error) {
	manifest, current, err := c.current(ctx)
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	next, err := basesecret.PromoteCandidate(manifest, candidateID, time.Now().UTC())
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	return next, c.publish(ctx, next, current)
}
func (c Controller) Retire(ctx context.Context, keyID string, approval basesecret.RetirementApproval) (basesecret.KeyringManifest, error) {
	manifest, current, err := c.current(ctx)
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	next, err := basesecret.RetireDecryptOnly(manifest, keyID, approval)
	if err != nil {
		return basesecret.KeyringManifest{}, err
	}
	return next, c.publish(ctx, next, current)
}

func (c Controller) current(ctx context.Context) (basesecret.KeyringManifest, string, error) {
	if c.Secrets == nil || c.KMS == nil || c.SecretID == "" {
		return basesecret.KeyringManifest{}, "", basesecret.ErrUnavailable
	}
	result, err := c.Secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(c.SecretID), VersionStage: aws.String("AWSCURRENT")})
	if err != nil || result.SecretString == nil || result.VersionId == nil {
		return basesecret.KeyringManifest{}, "", basesecret.ErrUnavailable
	}
	var manifest basesecret.KeyringManifest
	if json.Unmarshal([]byte(*result.SecretString), &manifest) != nil {
		return basesecret.KeyringManifest{}, "", basesecret.ErrInvalidKey
	}
	return manifest, *result.VersionId, nil
}
func (c Controller) publish(ctx context.Context, manifest basesecret.KeyringManifest, currentVersion string) error {
	raw, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	token := uuid.Must(uuid.NewV7()).String()
	put, err := c.Secrets.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(c.SecretID), SecretString: aws.String(string(raw)), ClientRequestToken: aws.String(token), VersionStages: []string{"AWSPENDING"}})
	if err != nil {
		return fmt.Errorf("publish pending keyring: %w", err)
	}
	if put == nil || put.VersionId == nil {
		return errors.New("publish pending keyring: missing version id")
	}
	_, err = c.Secrets.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{SecretId: aws.String(c.SecretID), VersionStage: aws.String("AWSCURRENT"), MoveToVersionId: put.VersionId, RemoveFromVersionId: aws.String(currentVersion)})
	if err != nil {
		return errors.Join(basesecret.ErrRotationConflict, err)
	}
	return nil
}
