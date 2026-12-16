package aws

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	secretstypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	basesecret "github.com/irovee/starter-base/secret"
)

type controllerSecretsStub struct {
	current       basesecret.KeyringManifest
	currentID     string
	pending       basesecret.KeyringManifest
	removedID     string
	movedID       string
	pendingStages []string
	clientToken   string
	getErr        error
}

func (s *controllerSecretsStub) GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	raw, _ := json.Marshal(s.current)
	return &secretsmanager.GetSecretValueOutput{SecretString: aws.String(string(raw)), VersionId: aws.String(s.currentID)}, nil
}
func (s *controllerSecretsStub) PutSecretValue(_ context.Context, input *secretsmanager.PutSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error) {
	if err := json.Unmarshal([]byte(aws.ToString(input.SecretString)), &s.pending); err != nil {
		return nil, err
	}
	s.pendingStages = append([]string(nil), input.VersionStages...)
	s.clientToken = aws.ToString(input.ClientRequestToken)
	return &secretsmanager.PutSecretValueOutput{VersionId: aws.String("pending-v2")}, nil
}

func TestControllerInitializePublishesOnlyWrappedActiveKey(t *testing.T) {
	secrets := &controllerSecretsStub{getErr: &secretstypes.ResourceNotFoundException{}}
	plaintext := []byte("11111111111111111111111111111111")
	manifest, err := (Controller{Secrets: secrets, KMS: generatorStub{plaintext: plaintext}, SecretID: "sit/algotrade/keyring"}).Initialize(context.Background(), "sit", "algotrade.broker_credentials", "arn:aws:kms:ap-south-1:590184041130:key/test")
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Generation != 1 || len(manifest.Keys) != 1 || manifest.Keys[0].State != basesecret.KeyActive {
		t.Fatalf("unexpected initialized manifest: %#v", manifest)
	}
	if len(secrets.clientToken) != 64 || len(secrets.pendingStages) != 1 || secrets.pendingStages[0] != "AWSCURRENT" {
		t.Fatalf("initial publication is not idempotent/current: token=%q stages=%v", secrets.clientToken, secrets.pendingStages)
	}
	if secrets.pending.Keys[0].WrappedKey != base64.RawStdEncoding.EncodeToString([]byte("kms-wrapped-key")) {
		t.Fatalf("manifest did not persist wrapped key: %#v", secrets.pending)
	}
	for i, value := range plaintext {
		if value != 0 {
			t.Fatalf("plaintext data key byte %d remained in generator buffer", i)
		}
	}
}

func TestControllerInitializeRefusesExistingManifest(t *testing.T) {
	secrets := &controllerSecretsStub{currentID: "current-v1", current: basesecret.KeyringManifest{SchemaVersion: 1}}
	_, err := (Controller{Secrets: secrets, KMS: generatorStub{plaintext: make([]byte, 32)}, SecretID: "manifest"}).Initialize(context.Background(), "sit", "algotrade.broker_credentials", "kms-key")
	if err == nil {
		t.Fatal("expected existing manifest to be rejected")
	}
}
func (s *controllerSecretsStub) UpdateSecretVersionStage(_ context.Context, input *secretsmanager.UpdateSecretVersionStageInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.UpdateSecretVersionStageOutput, error) {
	s.removedID = aws.ToString(input.RemoveFromVersionId)
	s.movedID = aws.ToString(input.MoveToVersionId)
	return &secretsmanager.UpdateSecretVersionStageOutput{}, nil
}

type generatorStub struct{ plaintext []byte }

func (g generatorStub) GenerateDataKey(_ context.Context, input *kms.GenerateDataKeyInput, _ ...func(*kms.Options)) (*kms.GenerateDataKeyOutput, error) {
	return &kms.GenerateDataKeyOutput{Plaintext: g.plaintext, CiphertextBlob: []byte("kms-wrapped-key")}, nil
}

func TestControllerPreparePublishesWrappedKeyAndZeroesPlaintext(t *testing.T) {
	activeID := "019c047a-0f59-7065-9537-0a56d4055803"
	secrets := &controllerSecretsStub{currentID: "current-v1", current: basesecret.KeyringManifest{
		SchemaVersion: 1, Generation: 4, Environment: "prod", Purpose: "algotrade.broker_credentials", KMSKeyARN: "arn:aws:kms:region:account:key/id",
		Keys: []basesecret.WrappedKeyVersion{{ID: activeID, State: basesecret.KeyActive, WrappedKey: base64.RawStdEncoding.EncodeToString([]byte("old-wrapped")), CreatedAt: time.Now().Add(-time.Hour)}},
	}}
	plaintext := []byte("11111111111111111111111111111111")
	next, err := (Controller{Secrets: secrets, KMS: generatorStub{plaintext: plaintext}, SecretID: "manifest"}).Prepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if next.Generation != 5 || len(next.Keys) != 2 || next.Keys[1].State != basesecret.KeyCandidate {
		t.Fatalf("unexpected prepared manifest: %#v", next)
	}
	if next.Keys[1].ID[:14] == activeID[:14] || next.Keys[1].WrappedKey != base64.RawStdEncoding.EncodeToString([]byte("kms-wrapped-key")) {
		t.Fatalf("candidate did not use a new UUIDv7 and wrapped KMS material: %#v", next.Keys[1])
	}
	for i, value := range plaintext {
		if value != 0 {
			t.Fatalf("plaintext data key byte %d remained in generator buffer", i)
		}
	}
	if len(secrets.pendingStages) != 1 || secrets.pendingStages[0] != "AWSPENDING" || secrets.removedID != "current-v1" || secrets.movedID != "pending-v2" {
		t.Fatalf("manifest publication was not staged atomically: %#v", secrets)
	}
}
