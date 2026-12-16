package events

import "testing"

func TestConfigValidateNoopAllowsEmptyAWSFields(t *testing.T) {
	if err := (Config{Provider: ProviderNoop}).Validate(); err != nil {
		t.Fatalf("validate noop: %v", err)
	}
}

func TestConfigValidateNoopRejectsEnabledConsumer(t *testing.T) {
	if err := (Config{Provider: ProviderNoop, ConsumerEnabled: true}).Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestConfigValidateAWSRequiresConsumerQueueWhenEnabled(t *testing.T) {
	cfg := Config{
		Provider:        ProviderAWSSNSSQS,
		ConsumerEnabled: true,
		AWSRegion:       "ap-south-1",
		SNSTopicARN:     "arn:aws:sns:ap-south-1:123456789012:events",
		SQSMaxMessages:  10,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestConfigValidateRejectsUnknownProvider(t *testing.T) {
	if err := (Config{Provider: "rabbit"}).Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestConfigValidateRejectsNonHTTPSEndpoint(t *testing.T) {
	cfg := Config{
		Provider:       ProviderAWSSNSSQS,
		AWSRegion:      "ap-south-1",
		AWSEndpoint:    "localstack:4566",
		SNSTopicARN:    "arn:aws:sns:ap-south-1:123456789012:events",
		SQSMaxMessages: 10,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error for non-URL endpoint")
	}
}

func TestConfigValidateAcceptsLocalSubstituteEndpoint(t *testing.T) {
	cfg := Config{
		Provider:                  ProviderAWSSNSSQS,
		AWSRegion:                 "ap-south-1",
		AWSEndpoint:               "http://localhost:4566",
		SNSTopicARN:               "arn:aws:sns:ap-south-1:123456789012:events",
		SQSMaxMessages:            10,
		SQSRedriveMaxReceiveCount: 8,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate endpoint override: %v", err)
	}
}
