package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sns/types"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/events"
)

type snsPublisher interface {
	Publish(context.Context, *sns.PublishInput, ...func(*sns.Options)) (*sns.PublishOutput, error)
}

// PublisherConfig configures SNS publishing.
type PublisherConfig struct {
	TopicARN string
	Now      func() time.Time
	Validate bool
}

// Publisher publishes events to one SNS topic.
type Publisher struct {
	client snsPublisher
	cfg    PublisherConfig
}

// NewPublisher creates an SNS-backed event publisher.
func NewPublisher(client snsPublisher, cfg PublisherConfig) (*Publisher, error) {
	if client == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "sns client is required", nil)
	}
	if strings.TrimSpace(cfg.TopicARN) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "sns topic arn is required", nil)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Publisher{client: client, cfg: cfg}, nil
}

// NewPublisherFromConfig builds an SNS client from the shared event config.
func NewPublisherFromConfig(ctx context.Context, cfg events.Config) (*Publisher, error) {
	awsCfg, err := loadAWSConfigFromEvents(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return NewPublisher(sns.NewFromConfig(awsCfg), PublisherConfig{
		TopicARN: cfg.SNSTopicARN,
		Validate: cfg.PublishValidate,
	})
}

// Publish sends one event to SNS.
func (p *Publisher) Publish(ctx context.Context, event events.Envelope) error {
	event = event.Normalize(p.cfg.Now)
	if p.cfg.Validate {
		if err := event.Validate(); err != nil {
			return err
		}
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	attributes := map[string]types.MessageAttributeValue{
		"event_type":    {DataType: stringPtr("String"), StringValue: stringPtr(event.EventType)},
		"event_version": {DataType: stringPtr("Number"), StringValue: stringPtr(fmt.Sprint(event.Version))},
		"source_module": {DataType: stringPtr("String"), StringValue: stringPtr(event.SourceModule)},
		"tenant_id":     {DataType: stringPtr("String"), StringValue: stringPtr(event.TenantID)},
	}
	if moduleKey, ok := event.Data["module_key"].(string); ok && strings.TrimSpace(moduleKey) != "" {
		attributes["module_key"] = types.MessageAttributeValue{DataType: stringPtr("String"), StringValue: stringPtr(strings.TrimSpace(moduleKey))}
	}
	_, err = p.client.Publish(ctx, &sns.PublishInput{
		TopicArn:          &p.cfg.TopicARN,
		Message:           stringPtr(string(body)),
		MessageAttributes: attributes,
	})
	return err
}

func stringPtr(value string) *string {
	return &value
}
