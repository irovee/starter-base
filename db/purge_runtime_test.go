package db

import (
	"context"
	"testing"
)

func TestPurgeEventProviderUsesNoopOutsideProduction(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("EVENT_PROVIDER", "noop")
	provider, err := purgeEventProvider(context.Background(), "catalog")
	if err != nil {
		t.Fatalf("purgeEventProvider: %v", err)
	}
	if provider.Consumer == nil || provider.Publisher == nil {
		t.Fatal("noop purge event provider is incomplete")
	}
}

func TestPurgeEventProviderFailsClosedInProduction(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("EVENT_PROVIDER", "noop")
	if _, err := purgeEventProvider(context.Background(), "catalog"); err == nil {
		t.Fatal("production purge runtime accepted noop event provider")
	}
}

func TestPurgeEventProviderRequiresDedicatedQueue(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("EVENT_PROVIDER", "aws_sns_sqs")
	t.Setenv("EVENT_AWS_REGION", "ap-south-1")
	t.Setenv("EVENT_SNS_TOPIC_ARN", "arn:aws:sns:ap-south-1:123456789012:events")
	t.Setenv("PURGE_EVENT_SQS_QUEUE_URL", "")
	t.Setenv("CATALOG_PURGE_EVENT_SQS_QUEUE_URL", "")
	if _, err := purgeEventProvider(context.Background(), "catalog"); err == nil {
		t.Fatal("production purge runtime accepted a shared or missing queue")
	}
}
