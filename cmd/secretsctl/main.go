package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	basesecret "github.com/irovee/starter-base/secret"
	baseawssecret "github.com/irovee/starter-base/secret/aws"
)

func main() {
	action := flag.String("action", "status", "init, status, prepare, promote, or retire")
	region := flag.String("region", "", "AWS region")
	secretID := flag.String("manifest-secret-id", "", "Secrets Manager keyring manifest identifier")
	environment := flag.String("environment", "", "keyring environment (required for init)")
	purpose := flag.String("purpose", "", "keyring purpose (required for init)")
	kmsKeyARN := flag.String("kms-key-arn", "", "KMS key ARN (required for init)")
	keyID := flag.String("key-id", "", "candidate or decrypt-only UUIDv7 key identifier")
	verified := flag.Bool("verified", false, "confirm full decrypt verification for retirement")
	remaining := flag.Int64("remaining", -1, "verified count of records using the retiring key")
	readyGeneration := flag.Int64("ready-generation", 0, "generation reported ready by every pod")
	flag.Parse()
	if *region == "" || *secretID == "" {
		fatal("region and manifest-secret-id are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(*region))
	if err != nil {
		fatal(err.Error())
	}
	secrets := secretsmanager.NewFromConfig(cfg)
	controller := baseawssecret.Controller{Secrets: secrets, KMS: kms.NewFromConfig(cfg), SecretID: *secretID}
	var manifest basesecret.KeyringManifest
	switch *action {
	case "init":
		if *environment == "" || *purpose == "" || *kmsKeyARN == "" {
			fatal("init requires environment, purpose, and kms-key-arn")
		}
		manifest, err = controller.Initialize(ctx, *environment, *purpose, *kmsKeyARN)
	case "status":
		manifest, err = baseawssecret.ManifestLoader{Client: secrets, SecretID: *secretID}.Load(ctx)
	case "prepare":
		manifest, err = controller.Prepare(ctx)
	case "promote":
		if *keyID == "" {
			fatal("key-id is required for promotion")
		}
		manifest, err = controller.Promote(ctx, *keyID)
	case "retire":
		if *keyID == "" || !*verified || *remaining < 0 || *readyGeneration < 1 {
			fatal("retire requires key-id, verified=true, remaining>=0, and ready-generation")
		}
		manifest, err = controller.Retire(ctx, *keyID, basesecret.RetirementApproval{Verified: *verified, RemainingRecords: *remaining, ReadyGeneration: *readyGeneration, Now: time.Now().UTC()})
	default:
		fatal("unsupported action")
	}
	if err != nil {
		fatal(err.Error())
	}
	status := struct {
		Environment string `json:"environment"`
		Purpose     string `json:"purpose"`
		Generation  int64  `json:"generation"`
		Keys        []struct {
			ID          string              `json:"id"`
			State       basesecret.KeyState `json:"state"`
			RetireAfter time.Time           `json:"retire_after,omitempty"`
		} `json:"keys"`
	}{Environment: manifest.Environment, Purpose: manifest.Purpose, Generation: manifest.Generation}
	for _, key := range manifest.Keys {
		status.Keys = append(status.Keys, struct {
			ID          string              `json:"id"`
			State       basesecret.KeyState `json:"state"`
			RetireAfter time.Time           `json:"retire_after,omitempty"`
		}{key.ID, key.State, key.RetireAfter})
	}
	_ = json.NewEncoder(os.Stdout).Encode(status)
}
func fatal(message string) { fmt.Fprintln(os.Stderr, message); os.Exit(1) }
