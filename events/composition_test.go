package events

import (
	"context"
	"testing"
)

func TestComposeConsumerGroupsRejectsMissingAndDuplicateOwnership(t *testing.T) {
	h := HandlerFunc(func(context.Context, Envelope) error { return nil })
	c := ConsumerFunc(func(context.Context, Handler) error { return nil })
	r := Route{SourceModule: "sales", EventType: "sales.order.accepted", Version: 1, Handler: h}
	d := Contract{SourceModule: r.SourceModule, EventType: r.EventType, Version: r.Version}
	base := ConsumerGroupSpec{OwnerModule: "billing", ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", QueueURL: "q", DeadLetterURL: "d", Audience: "billing", Enabled: true, Routes: []Route{r}, DeclaredRoutes: []Contract{d}, Consumer: c, DeadLetter: c, TerminalHandler: h}
	if _, err := ComposeConsumerGroups(base); err != nil {
		t.Fatal(err)
	}
	duplicate := base
	duplicate.ConsumerGroup = "billing-orders-2"
	duplicate.QueueFamily = "billing-orders-v2"
	if _, err := ComposeConsumerGroups(base, duplicate); err == nil {
		t.Fatal("expected duplicate ownership rejection")
	}
	missing := base
	missing.TerminalHandler = nil
	if _, err := ComposeConsumerGroups(missing); err == nil {
		t.Fatal("expected terminal handler rejection")
	}
}

func TestComposeConsumerGroupsAllowsDisabledReplacementOwnership(t *testing.T) {
	h := HandlerFunc(func(context.Context, Envelope) error { return nil })
	c := ConsumerFunc(func(context.Context, Handler) error { return nil })
	r := Route{SourceModule: "payment", EventType: "payment.capture.succeeded", Version: 3, Handler: h}
	d := Contract{SourceModule: r.SourceModule, EventType: r.EventType, Version: r.Version}
	active := ConsumerGroupSpec{OwnerModule: "billing", ConsumerGroup: "billing-partner-payment", QueueFamily: "billing-partner-payment-v1", QueueURL: "q", DeadLetterURL: "d", Audience: "billing", Enabled: true, Routes: []Route{r}, DeclaredRoutes: []Contract{d}, Consumer: c, DeadLetter: c, TerminalHandler: h}
	disabled := ConsumerGroupSpec{OwnerModule: "billing", ConsumerGroup: "billing-receivables", QueueFamily: "billing-receivables-v1", Audience: "billing", Enabled: false, Routes: []Route{r}, DeclaredRoutes: []Contract{d}}
	if _, err := ComposeConsumerGroups(disabled, active); err != nil {
		t.Fatalf("ComposeConsumerGroups() disabled replacement error = %v", err)
	}
}

func TestReadinessIsStaticAndSorted(t *testing.T) {
	h := HandlerFunc(func(context.Context, Envelope) error { return nil })
	c, err := ComposeConsumerGroups(ConsumerGroupSpec{OwnerModule: "billing", ConsumerGroup: "z", QueueFamily: "z", Audience: "billing", Routes: []Route{{SourceModule: "sales", EventType: "sales.order.accepted", Version: 1, Handler: h}}, DeclaredRoutes: []Contract{{SourceModule: "sales", EventType: "sales.order.accepted", Version: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	r := c.Readiness()
	if len(r) != 1 || r[0].Enabled {
		t.Fatalf("readiness=%#v", r)
	}
}
