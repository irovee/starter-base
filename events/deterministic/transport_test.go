package deterministic

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/irovee/starter-base/events"
)

func TestTransportVisibilityRetryDLQAndFamilyIsolation(t *testing.T) {
	start := time.Date(2026, 8, 11, 0, 0, 0, 0, time.UTC)
	route := events.Contract{SourceModule: "sales", EventType: "sales.order.accepted", Version: 1}
	tr, err := New(start, FamilyConfig{Name: "billing", Routes: []events.Contract{route}, VisibilityTimeout: time.Second, MaxReceiveCount: 1}, FamilyConfig{Name: "notification", Routes: []events.Contract{route}, VisibilityTimeout: time.Second, MaxReceiveCount: 2})
	if err != nil {
		t.Fatal(err)
	}
	e := events.Envelope{EventID: "e", SourceModule: route.SourceModule, EventType: route.EventType, Version: 1, OccurredAt: start}
	if err := tr.Publish(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	d, ok, _ := tr.take(context.Background(), "billing", false)
	if !ok || d.Envelope.EventID != "e" {
		t.Fatal("missing delivery")
	}
	if err := tr.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	_, _, _ = tr.take(context.Background(), "billing", false)
	s := tr.Snapshot()
	if s["billing"].Dead != 1 || s["notification"].Pending != 1 {
		t.Fatalf("snapshot=%#v", s)
	}
}

func TestTransportRetriesFailedDurableRedriveWithoutBusinessRedelivery(t *testing.T) {
	start := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	route := events.Contract{SourceModule: "sales", EventType: "sales.order.accepted", Version: 1}
	var records []RedriveEvidence
	sink := RedriveSinkFunc(func(_ context.Context, evidence RedriveEvidence) error {
		records = append(records, evidence)
		if len(records) == 1 {
			return errors.New("transaction rolled back")
		}
		return nil
	})
	tr, err := New(start, FamilyConfig{Name: "billing", Routes: []events.Contract{route}, VisibilityTimeout: time.Second, MaxReceiveCount: 1, RedriveSink: sink})
	if err != nil {
		t.Fatal(err)
	}
	envelope := events.Envelope{EventID: "event-1", SourceModule: route.SourceModule, EventType: route.EventType, Version: 1, OccurredAt: start}
	if err := tr.Publish(context.Background(), envelope); err != nil {
		t.Fatal(err)
	}
	delivery, ok, err := tr.take(context.Background(), "billing", false)
	if err != nil || !ok {
		t.Fatalf("first delivery ok=%v err=%v", ok, err)
	}
	if err := tr.markFailure("billing", delivery.Receipt, errors.New("owner unavailable"), nil); err != nil {
		t.Fatal(err)
	}
	if err := tr.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tr.take(context.Background(), "billing", false); err == nil {
		t.Fatal("expected durable redrive rollback")
	}
	if snapshot := tr.Snapshot()["billing"]; snapshot.Pending != 1 || snapshot.Dead != 0 {
		t.Fatalf("rollback snapshot=%#v", snapshot)
	}
	if _, ok, err := tr.take(context.Background(), "billing", false); err != nil || ok {
		t.Fatalf("redrive retry ok=%v err=%v", ok, err)
	}
	if len(records) != 2 || records[0].ReceiveCount != 1 || records[1].ReceiveCount != 1 || records[0].LastError != "owner unavailable" || !records[0].FailedAt.Equal(records[1].FailedAt) {
		t.Fatalf("redrive evidence=%#v", records)
	}
	if snapshot := tr.Snapshot()["billing"]; snapshot.Pending != 0 || snapshot.Dead != 1 {
		t.Fatalf("committed snapshot=%#v", snapshot)
	}
}

func TestTransportRejectsReverseTime(t *testing.T) {
	tr, _ := New(time.Now(), FamilyConfig{Name: "x", VisibilityTimeout: time.Second, MaxReceiveCount: 1})
	if !errors.Is(tr.Advance(-time.Second), nil) {
	} else {
		t.Fatal("expected error")
	}
}
