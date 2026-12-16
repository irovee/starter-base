package aws

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/irovee/starter-base/events"
)

type fakeSNS struct {
	input *sns.PublishInput
}

func (f *fakeSNS) Publish(_ context.Context, input *sns.PublishInput, _ ...func(*sns.Options)) (*sns.PublishOutput, error) {
	f.input = input
	return &sns.PublishOutput{}, nil
}

func TestPublisherPublishesEnvelopeJSONAndAttributes(t *testing.T) {
	client := &fakeSNS{}
	publisher, err := NewPublisher(client, PublisherConfig{
		TopicARN: "arn:aws:sns:ap-south-1:123456789012:events",
		Now:      func() time.Time { return time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC) },
		Validate: true,
	})
	if err != nil {
		t.Fatalf("new publisher: %v", err)
	}

	err = publisher.Publish(context.Background(), events.Envelope{
		EventID:      "evt-1",
		EventType:    "auth.tenant.created",
		SourceModule: "auth",
		TenantID:     "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if client.input == nil || client.input.Message == nil {
		t.Fatal("expected publish input")
	}
	var got events.Envelope
	if err := json.Unmarshal([]byte(*client.input.Message), &got); err != nil {
		t.Fatalf("message json: %v", err)
	}
	if got.Version != 1 || got.EventType != "auth.tenant.created" {
		t.Fatalf("unexpected event: %+v", got)
	}
	if *client.input.MessageAttributes["tenant_id"].StringValue != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("tenant attribute = %q", *client.input.MessageAttributes["tenant_id"].StringValue)
	}
	if *client.input.MessageAttributes["event_version"].StringValue != "1" {
		t.Fatal("event version attribute missing")
	}
}

func TestPublisherAddsPurgeModuleRoutingAttribute(t *testing.T) {
	client := &fakeSNS{}
	publisher, _ := NewPublisher(client, PublisherConfig{TopicARN: "arn:aws:sns:ap-south-1:123456789012:events", Validate: true})
	err := publisher.Publish(context.Background(), events.Envelope{EventID: "attempt-1", EventType: "auth.module_data.purge_requested", Version: 2, SourceModule: "auth", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Data: map[string]any{"module_key": "billing"}})
	if err != nil {
		t.Fatal(err)
	}
	if *client.input.MessageAttributes["module_key"].StringValue != "billing" {
		t.Fatal("module routing attribute missing")
	}
}
