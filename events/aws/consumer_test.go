package aws

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/observability"
)

type fakeSQS struct {
	messages []types.Message
	deleted  int
}

func (f *fakeSQS) ReceiveMessage(ctx context.Context, _ *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	if len(f.messages) == 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := &sqs.ReceiveMessageOutput{Messages: f.messages}
	f.messages = nil
	return out, nil
}

func (f *fakeSQS) DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	f.deleted++
	return &sqs.DeleteMessageOutput{}, nil
}

func TestDecodeSQSBodySupportsRawEnvelope(t *testing.T) {
	body := `{"event_id":"evt-1","event_type":"auth.tenant.created","version":1,"occurred_at":"2026-07-21T12:00:00Z","source_module":"auth"}`
	event, err := DecodeSQSBody(body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if event.EventType != "auth.tenant.created" {
		t.Fatalf("event type = %q", event.EventType)
	}
}

func TestDecodeSQSBodySupportsSNSWrappedEnvelope(t *testing.T) {
	inner := `{"event_id":"evt-1","event_type":"auth.tenant.created","version":1,"occurred_at":"2026-07-21T12:00:00Z","source_module":"auth"}`
	wrapped, err := json.Marshal(map[string]any{"Message": inner})
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	event, err := DecodeSQSBodyWithFormat(string(wrapped), WireFormatSNSWrapper)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if event.EventID != "evt-1" {
		t.Fatalf("event id = %q", event.EventID)
	}
}

func TestConsumerDeletesMessageAfterSuccessfulHandle(t *testing.T) {
	body := `{"event_id":"evt-1","event_type":"auth.tenant.created","version":1,"occurred_at":"2026-07-21T12:00:00Z","source_module":"auth"}`
	receipt := "receipt-1"
	client := &fakeSQS{messages: []types.Message{{Body: &body, ReceiptHandle: &receipt}}}
	consumer, err := NewConsumer(client, ConsumerConfig{
		QueueURL:          "https://sqs.ap-south-1.amazonaws.com/123/events",
		MaxMessages:       1,
		WaitTime:          time.Second,
		VisibilityTimeout: time.Second,
		Validate:          true,
		Logger:            observability.NopLogger(),
	})
	if err != nil {
		t.Fatalf("new consumer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	err = consumer.Start(ctx, events.HandlerFunc(func(context.Context, events.Envelope) error {
		cancel()
		return nil
	}))
	if err != context.Canceled {
		t.Fatalf("start err = %v, want context canceled", err)
	}
	if client.deleted != 1 {
		t.Fatalf("deleted = %d, want 1", client.deleted)
	}
}
