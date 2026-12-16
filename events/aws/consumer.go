package aws

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/observability"
)

type sqsConsumer interface {
	ReceiveMessage(context.Context, *sqs.ReceiveMessageInput, ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// ConsumerConfig configures SQS consuming.
type ConsumerConfig struct {
	QueueURL               string
	MaxMessages            int
	WaitTime               time.Duration
	VisibilityTimeout      time.Duration
	Validate               bool
	Logger                 observability.Logger
	DeliveryKind           string
	RedriveMaxReceiveCount int
	WireFormat             WireFormat
}

type WireFormat = events.WireFormat

const (
	WireFormatRawEnvelope = events.WireFormatRawEnvelope
	WireFormatSNSWrapper  = events.WireFormatSNSWrapper
)

// Consumer consumes SQS messages and dispatches decoded base event envelopes.
type Consumer struct {
	client sqsConsumer
	cfg    ConsumerConfig
}

// NewConsumer creates an SQS-backed event consumer.
func NewConsumer(client sqsConsumer, cfg ConsumerConfig) (*Consumer, error) {
	if client == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "sqs client is required", nil)
	}
	if strings.TrimSpace(cfg.QueueURL) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "sqs queue url is required", nil)
	}
	if cfg.MaxMessages <= 0 {
		cfg.MaxMessages = 10
	}
	if cfg.MaxMessages > 10 {
		return nil, baseerrors.New(baseerrors.KindValidation, "sqs max messages must be <= 10", nil)
	}
	if cfg.WaitTime <= 0 {
		cfg.WaitTime = 20 * time.Second
	}
	if cfg.VisibilityTimeout <= 0 {
		cfg.VisibilityTimeout = 30 * time.Second
	}
	if strings.TrimSpace(cfg.DeliveryKind) == "" {
		cfg.DeliveryKind = "business"
	}
	if cfg.WireFormat == "" {
		cfg.WireFormat = WireFormatRawEnvelope
	}
	if cfg.WireFormat != WireFormatRawEnvelope && cfg.WireFormat != WireFormatSNSWrapper {
		return nil, baseerrors.New(baseerrors.KindValidation, "explicit supported sqs wire format is required", nil)
	}
	cfg.Logger = observability.NormalizeLogger(cfg.Logger)
	return &Consumer{client: client, cfg: cfg}, nil
}

// NewConsumerFromConfig builds an SQS client from the shared event config.
func NewConsumerFromConfig(ctx context.Context, cfg events.Config, logger observability.Logger) (*Consumer, error) {
	awsCfg, err := loadAWSConfigFromEvents(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return NewConsumer(sqs.NewFromConfig(awsCfg), ConsumerConfig{
		QueueURL:               cfg.SQSQueueURL,
		MaxMessages:            cfg.SQSMaxMessages,
		WaitTime:               cfg.SQSWaitTime,
		VisibilityTimeout:      cfg.SQSVisibility,
		Validate:               cfg.ConsumeValidate,
		Logger:                 logger,
		DeliveryKind:           "business",
		RedriveMaxReceiveCount: cfg.SQSRedriveMaxReceiveCount,
		WireFormat:             cfg.WireFormat,
	})
}

func NewDeadLetterConsumerFromConfig(ctx context.Context, cfg events.Config, logger observability.Logger) (*Consumer, error) {
	awsCfg, err := loadAWSConfigFromEvents(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return NewConsumer(sqs.NewFromConfig(awsCfg), ConsumerConfig{QueueURL: cfg.SQSDLQURL, MaxMessages: cfg.SQSMaxMessages, WaitTime: cfg.SQSWaitTime, VisibilityTimeout: cfg.SQSVisibility, Validate: cfg.ConsumeValidate, Logger: logger, DeliveryKind: "dead_letter", RedriveMaxReceiveCount: cfg.SQSRedriveMaxReceiveCount, WireFormat: cfg.WireFormat})
}

// Start blocks while polling SQS until ctx is cancelled.
func (c *Consumer) Start(ctx context.Context, handler events.Handler) error {
	if handler == nil {
		return baseerrors.New(baseerrors.KindValidation, "event handler is required", nil)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		out, err := c.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:                    &c.cfg.QueueURL,
			MaxNumberOfMessages:         int32(c.cfg.MaxMessages),
			WaitTimeSeconds:             int32(c.cfg.WaitTime / time.Second),
			VisibilityTimeout:           int32(c.cfg.VisibilityTimeout / time.Second),
			MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameApproximateReceiveCount},
		})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			c.cfg.Logger.Error(ctx, "event consumer receive failed", observability.Fields{"error": err})
			continue
		}
		for _, msg := range out.Messages {
			if err := c.handleMessage(ctx, handler, msg); err != nil {
				c.cfg.Logger.Error(ctx, "event consumer message failed", observability.Fields{"error": err})
			}
		}
	}
}

func (c *Consumer) handleMessage(ctx context.Context, handler events.Handler, msg types.Message) error {
	event, err := DecodeSQSBodyWithFormat(stringValue(msg.Body), c.cfg.WireFormat)
	if err != nil {
		return err
	}
	if c.cfg.Validate {
		if err := event.Validate(); err != nil {
			return err
		}
	}
	if event.Metadata == nil {
		event.Metadata = map[string]any{}
	}
	event.Metadata["delivery_kind"] = c.cfg.DeliveryKind
	if c.cfg.RedriveMaxReceiveCount > 0 {
		event.Metadata["redrive_max_receive_count"] = c.cfg.RedriveMaxReceiveCount
	}
	if value := strings.TrimSpace(msg.Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)]); value != "" {
		event.Metadata["approximate_receive_count"] = value
	}
	if err := handler.Handle(ctx, event); err != nil {
		return err
	}
	receipt := stringValue(msg.ReceiptHandle)
	if receipt == "" {
		return baseerrors.New(baseerrors.KindValidation, "sqs receipt handle is required", nil)
	}
	_, err = c.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      &c.cfg.QueueURL,
		ReceiptHandle: &receipt,
	})
	return err
}

// DecodeSQSBody decodes the repository-standard raw envelope only.
func DecodeSQSBody(body string) (events.Envelope, error) {
	return DecodeSQSBodyWithFormat(body, WireFormatRawEnvelope)
}

// DecodeSQSBodyWithFormat parses exactly one configured wire shape.
func DecodeSQSBodyWithFormat(body string, format WireFormat) (events.Envelope, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return events.Envelope{}, baseerrors.New(baseerrors.KindValidation, "sqs body is empty", nil)
	}
	decode := func(raw []byte, dst any) error {
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(dst); err != nil {
			return err
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return baseerrors.New(baseerrors.KindValidation, "multiple json values are not supported", err)
		}
		return nil
	}
	var event events.Envelope
	if format == WireFormatRawEnvelope {
		if err := decode([]byte(body), &event); err != nil {
			return events.Envelope{}, err
		}
		return event, nil
	}
	if format != WireFormatSNSWrapper {
		return events.Envelope{}, baseerrors.New(baseerrors.KindValidation, "unsupported sqs wire format", nil)
	}
	var wrapped struct {
		Message string `json:"Message"`
	}
	if err := decode([]byte(body), &wrapped); err != nil {
		return events.Envelope{}, err
	}
	if strings.TrimSpace(wrapped.Message) == "" {
		return events.Envelope{}, baseerrors.New(baseerrors.KindValidation, "sns message is empty", nil)
	}
	if err := decode([]byte(wrapped.Message), &event); err != nil {
		return events.Envelope{}, err
	}
	return event, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
