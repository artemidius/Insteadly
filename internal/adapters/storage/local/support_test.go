package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestLocalSupportRequestWriteAuditIsAtomicAndRetryAudited(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	owner := domain.UserID("local-owner")
	request := domain.SupportRequest{
		ID: "local-request-1", UserID: owner, ReceiptReference: "SR-local-request-1",
		Category: domain.SupportCategoryCall, Message: "local atomic message",
		Source: domain.SupportRequestSourceEmail, SourceEvidence: "local-evidence",
		Status: domain.SupportRequestStatusReceived, IdempotencyKey: "local-key-1",
		CreatedAt: now, UpdatedAt: now, LastActor: "local-operator",
		LastReasonCode: domain.SupportReasonOperatorIntake,
	}
	event := domain.SupportRequestEvent{
		ID: "local-event-1", RequestID: request.ID, UserID: owner, Actor: "local-operator",
		ActorKind: "operator", Action: "recorded", ReasonCode: domain.SupportReasonOperatorIntake,
		CreatedAt: now,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: "operator",
		ActorUserID: "local-operator", ActorRole: domain.SupportRoleSupportAgent,
		Action: "support.request.intake", SubjectType: domain.SupportSubjectSupportRequest,
		Outcome: "allowed", ReasonCode: domain.SupportReasonOperatorIntake,
	}

	auditPath := filepath.Join(dir, "support", "audit.jsonl")
	if err := os.Mkdir(auditPath, 0o700); err != nil {
		t.Fatalf("force audit failure: %v", err)
	}
	if _, _, err := store.CreateSupportRequestWithAudit(ctx, request, event, audit); err == nil {
		t.Fatal("support write succeeded while operator audit append failed")
	}
	if _, err := store.GetSupportRequestMetadata(ctx, request.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("failed audit left a committed request: %v", err)
	}
	if events, err := store.ListSupportRequestEventsForUser(ctx, owner, 10); err != nil || len(events) != 0 {
		t.Fatalf("failed audit left request events: %+v, %v", events, err)
	}
	if err := os.Remove(auditPath); err != nil {
		t.Fatal(err)
	}
	saved, duplicate, err := store.CreateSupportRequestWithAudit(ctx, request, event, audit)
	if err != nil || duplicate || saved.ID != request.ID {
		t.Fatalf("create after audit recovery = %+v, %v, %v", saved, duplicate, err)
	}
	again, duplicate, err := store.CreateSupportRequestWithAudit(ctx, request, event, audit)
	if err != nil || !duplicate || again.ID != request.ID {
		t.Fatalf("duplicate create = %+v, %v, %v", again, duplicate, err)
	}
	audits, _, err := store.ListOperatorAudit(ctx, 100, "")
	if err != nil || len(audits) != 2 {
		t.Fatalf("operator audit rows = %d, %v", len(audits), err)
	}
	events, err := store.ListSupportRequestEventsForUser(ctx, owner, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("request events after duplicate = %d, %v", len(events), err)
	}

	if err := os.Remove(auditPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(auditPath, 0o700); err != nil {
		t.Fatal(err)
	}
	transitionEvent := domain.SupportRequestEvent{
		ID: "local-event-2", RequestID: request.ID, UserID: owner, Actor: "local-operator",
		ActorKind: "operator", Action: "status_changed", ReasonCode: domain.SupportReasonTriage,
		CreatedAt: now,
	}
	transitionAudit := audit
	transitionAudit.ID = domain.NewOperatorAuditID()
	transitionAudit.Action = "support.request.status"
	transitionAudit.ReasonCode = domain.SupportReasonTriage
	if err := store.TransitionSupportRequestWithAudit(ctx, request.ID,
		[]string{domain.SupportRequestStatusReceived}, domain.SupportRequestStatusUnderReview,
		domain.SupportReasonTriage, "local-operator", now, nil, transitionEvent,
		transitionAudit); err == nil {
		t.Fatal("status succeeded while operator audit append failed")
	}
	meta, err := store.GetSupportRequestMetadata(ctx, request.ID)
	if err != nil || meta.Status != domain.SupportRequestStatusReceived {
		t.Fatalf("audit failure committed status: %+v, %v", meta, err)
	}
	if err := os.Remove(auditPath); err != nil {
		t.Fatal(err)
	}
	if err := store.TransitionSupportRequestWithAudit(ctx, request.ID,
		[]string{domain.SupportRequestStatusReceived}, domain.SupportRequestStatusUnderReview,
		domain.SupportReasonTriage, "local-operator", now, nil, transitionEvent,
		transitionAudit); err != nil {
		t.Fatalf("status retry after audit recovery: %v", err)
	}
	meta, err = store.GetSupportRequestMetadata(ctx, request.ID)
	if err != nil || meta.Status != domain.SupportRequestStatusUnderReview {
		t.Fatalf("status after retry: %+v, %v", meta, err)
	}
	events, err = store.ListSupportRequestEventsForUser(ctx, owner, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("request events after status retry = %d, %v", len(events), err)
	}
}
