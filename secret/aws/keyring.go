package aws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	basesecret "github.com/irovee/starter-base/secret"
)

type SecretsManagerAPI interface {
	GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

type KMSAPI interface {
	Decrypt(context.Context, *kms.DecryptInput, ...func(*kms.Options)) (*kms.DecryptOutput, error)
}

type ManifestLoader struct {
	Client   SecretsManagerAPI
	SecretID string
}

func (l ManifestLoader) Load(ctx context.Context) (basesecret.KeyringManifest, error) {
	if l.Client == nil || strings.TrimSpace(l.SecretID) == "" {
		return basesecret.KeyringManifest{}, basesecret.ErrUnavailable
	}
	result, err := l.Client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &l.SecretID, VersionStage: stringPointer("AWSCURRENT")})
	if err != nil || result.SecretString == nil {
		return basesecret.KeyringManifest{}, fmt.Errorf("%w: fetch keyring manifest", basesecret.ErrUnavailable)
	}
	var manifest basesecret.KeyringManifest
	decoder := json.NewDecoder(strings.NewReader(*result.SecretString))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return basesecret.KeyringManifest{}, basesecret.ErrInvalidKey
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return basesecret.KeyringManifest{}, basesecret.ErrInvalidKey
	}
	return manifest, nil
}

type Unwrapper struct{ Client KMSAPI }

func (u Unwrapper) Unwrap(ctx context.Context, ciphertext []byte, encryptionContext map[string]string) ([]byte, error) {
	if u.Client == nil || len(ciphertext) == 0 {
		return nil, basesecret.ErrUnavailable
	}
	result, err := u.Client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: ciphertext, EncryptionContext: encryptionContext})
	if err != nil || len(result.Plaintext) != 32 {
		return nil, basesecret.ErrInvalidKey
	}
	return result.Plaintext, nil
}

type Config struct {
	Region           string
	ManifestSecretID string
	Environment      string
	Purpose          string
}

func Load(ctx context.Context, cfg Config) (*basesecret.MemoryKeyring, error) {
	if strings.TrimSpace(cfg.Region) == "" || strings.TrimSpace(cfg.ManifestSecretID) == "" || strings.TrimSpace(cfg.Environment) == "" || strings.TrimSpace(cfg.Purpose) == "" {
		return nil, basesecret.ErrUnavailable
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(cfg.Region))
	if err != nil {
		return nil, fmt.Errorf("%w: load AWS configuration", basesecret.ErrUnavailable)
	}
	keyring, err := basesecret.LoadMemoryKeyring(ctx, ManifestLoader{Client: secretsmanager.NewFromConfig(awsCfg), SecretID: cfg.ManifestSecretID}, Unwrapper{Client: kms.NewFromConfig(awsCfg)})
	if err != nil {
		return nil, err
	}
	status := keyring.Status()
	if status.Environment != cfg.Environment || status.Purpose != cfg.Purpose {
		keyring.Destroy()
		return nil, errors.New("keyring manifest scope mismatch")
	}
	return keyring, nil
}

func stringPointer(value string) *string { return &value }
