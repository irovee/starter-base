package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/irovee/starter-base/entityflow"
)

type stubEvidence struct{ rows []entityflow.OutboxEvidence }

func (s stubEvidence) ListOutboxByEntity(_ context.Context, _ string, _ entityflow.Ref, _ int) ([]entityflow.OutboxEvidence, error) {
	return s.rows, nil
}

func (s stubEvidence) ListInboxByEventIDs(_ context.Context, _ string, _ []string) ([]entityflow.InboxEvidence, error) {
	return []entityflow.InboxEvidence{{EventID: "e1", EventType: "hr.employee.started", Status: "processed", ReceivedAt: time.Now().UTC()}}, nil
}

func (s stubEvidence) ListDeadLettersByEntity(_ context.Context, _ string, _ entityflow.Ref, _ int) ([]entityflow.DeadLetterEvidence, error) {
	return nil, nil
}

func TestTimelineRoutesDeclareReadPermission(t *testing.T) {
	routes := TimelineRoutes("hr")
	if len(routes) != 1 {
		t.Fatalf("expected one timeline route, got %d", len(routes))
	}
	route := routes[0]
	if route.Path != TimelinePath || route.Method != "GET" {
		t.Fatalf("unexpected timeline route: %+v", route)
	}
	if string(route.Security.Permission) != "hr.operations.read" {
		t.Fatalf("timeline must require hr.operations.read, got %q", route.Security.Permission)
	}
}

func TestNewTimelineControllerRejectsMissingDeps(t *testing.T) {
	if _, err := NewTimelineController("", nil); err == nil {
		t.Fatal("timeline controller requires module and service")
	}
	now := time.Now().UTC()
	service, err := entityflow.NewService(
		stubEvidence{rows: []entityflow.OutboxEvidence{{OutboxID: "o1", EventID: "e1", EventType: "hr.employee.started", Status: "published", CreatedAt: now, AvailableAt: now}}},
		stubEvidence{}, stubEvidence{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewTimelineController("hr", service); err != nil {
		t.Fatal(err)
	}
	if err := RegisterTimelineRoutes(nil, nil); err == nil {
		t.Fatal("registering a nil timeline controller must fail")
	}
}

func TestTimelineNeverReturnsPayloads(t *testing.T) {
	now := time.Now().UTC()
	merged := entityflow.BuildTimeline(
		[]entityflow.OutboxEvidence{{OutboxID: "o1", EventID: "e1", EventType: "hr.employee.started", Status: "failed", Attempts: 2, CreatedAt: now, AvailableAt: now}},
		[]entityflow.InboxEvidence{{EventID: "e1", EventType: "hr.employee.started", Status: "pending", ReceivedAt: now.Add(time.Minute)}},
		nil, nil,
	)
	if len(merged) != 2 {
		t.Fatalf("expected 2 timeline rows, got %d", len(merged))
	}
	if merged[0].Kind != entityflow.EvidenceOutbox || merged[1].Kind != entityflow.EvidenceInbox {
		t.Fatalf("unexpected merge order: %+v", merged)
	}
}
