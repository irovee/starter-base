package events

import (
	"strings"
	"time"

	baseenv "github.com/irovee/starter-base/env"
	baseerrors "github.com/irovee/starter-base/errors"
)

const (
	ProviderNoop      = "noop"
	ProviderAWSSNSSQS = "aws_sns_sqs"
)

type WireFormat string

const (
	WireFormatRawEnvelope WireFormat = "raw_envelope"
	WireFormatSNSWrapper  WireFormat = "sns_wrapper"
)

// Config captures common event provider settings. Provider-specific packages
// may project this into concrete adapter configs.
type Config struct {
	Provider                  string
	ConsumerEnabled           bool
	ConsumerGroup             string
	AWSRegion                 string
	AWSEndpoint               string
	SNSTopicARN               string
	SQSQueueURL               string
	SQSDLQURL                 string
	DLQConsumerEnabled        bool
	SQSRedriveMaxReceiveCount int
	SQSMaxMessages            int
	SQSWaitTime               time.Duration
	SQSVisibility             time.Duration
	PublishValidate           bool
	ConsumeValidate           bool
	WireFormat                WireFormat
}

// LoadConfigFromEnv loads the standard EVENT_* environment contract.
func LoadConfigFromEnv() Config {
	return Config{
		Provider:                  normalizeProvider(baseenv.String("EVENT_PROVIDER", ProviderNoop)),
		ConsumerEnabled:           baseenv.BoolOr("EVENT_CONSUMER_ENABLED", false),
		ConsumerGroup:             baseenv.String("EVENT_CONSUMER_GROUP", ""),
		AWSRegion:                 baseenv.String("EVENT_AWS_REGION", ""),
		AWSEndpoint:               strings.TrimSpace(baseenv.String("EVENT_AWS_ENDPOINT", "")),
		SNSTopicARN:               baseenv.String("EVENT_SNS_TOPIC_ARN", ""),
		SQSQueueURL:               baseenv.String("EVENT_SQS_QUEUE_URL", ""),
		SQSDLQURL:                 baseenv.String("EVENT_SQS_DLQ_URL", ""),
		DLQConsumerEnabled:        baseenv.BoolOr("EVENT_DLQ_CONSUMER_ENABLED", false),
		SQSRedriveMaxReceiveCount: baseenv.IntOr("EVENT_SQS_REDRIVE_MAX_RECEIVE_COUNT", 8),
		SQSMaxMessages:            baseenv.IntOr("EVENT_SQS_MAX_MESSAGES", 10),
		SQSWaitTime:               baseenv.DurationSecondsOr("EVENT_SQS_WAIT_TIME", 20*time.Second),
		SQSVisibility:             baseenv.DurationSecondsOr("EVENT_SQS_VISIBILITY_TIMEOUT", 30*time.Second),
		PublishValidate:           baseenv.BoolOr("EVENT_PUBLISH_VALIDATE", true),
		ConsumeValidate:           baseenv.BoolOr("EVENT_CONSUME_VALIDATE", true),
		WireFormat:                WireFormat(baseenv.String("EVENT_SQS_WIRE_FORMAT", string(WireFormatRawEnvelope))),
	}
}

// Validate checks the config required by the selected provider.
func (c Config) Validate() error {
	switch normalizeProvider(c.Provider) {
	case "", ProviderNoop:
		if c.ConsumerEnabled {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_CONSUMER_ENABLED requires a non-noop EVENT_PROVIDER", nil)
		}
		return nil
	case ProviderAWSSNSSQS:
		if c.WireFormat == "" {
			c.WireFormat = WireFormatRawEnvelope
		}
		if c.WireFormat != WireFormatRawEnvelope && c.WireFormat != WireFormatSNSWrapper {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SQS_WIRE_FORMAT must select one supported exact shape", nil)
		}
		if strings.TrimSpace(c.AWSRegion) == "" {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_AWS_REGION is required", nil)
		}
		if c.AWSEndpoint != "" && !strings.HasPrefix(c.AWSEndpoint, "http://") && !strings.HasPrefix(c.AWSEndpoint, "https://") {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_AWS_ENDPOINT must be an http(s) URL", nil)
		}
		if strings.TrimSpace(c.SNSTopicARN) == "" {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SNS_TOPIC_ARN is required", nil)
		}
		if c.ConsumerEnabled && strings.TrimSpace(c.SQSQueueURL) == "" {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SQS_QUEUE_URL is required when EVENT_CONSUMER_ENABLED=true", nil)
		}
		if c.DLQConsumerEnabled && strings.TrimSpace(c.SQSDLQURL) == "" {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SQS_DLQ_URL is required when EVENT_DLQ_CONSUMER_ENABLED=true", nil)
		}
		if c.SQSRedriveMaxReceiveCount < 1 {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SQS_REDRIVE_MAX_RECEIVE_COUNT must be positive", nil)
		}
		if c.SQSMaxMessages <= 0 || c.SQSMaxMessages > 10 {
			return baseerrors.New(baseerrors.KindValidation, "EVENT_SQS_MAX_MESSAGES must be between 1 and 10", nil)
		}
		return nil
	default:
		return baseerrors.New(baseerrors.KindValidation, "unsupported EVENT_PROVIDER "+c.Provider, nil)
	}
}

func normalizeProvider(provider string) string {
	return strings.ToLower(strings.TrimSpace(provider))
}
