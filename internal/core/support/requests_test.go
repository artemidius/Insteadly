package support_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

const requestSentinel = "SENTINEL_SUPPORT_MESSAGE_CONTENT"

func TestSupportRequestIntakeIdempotencyAndOwnership(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	view, duplicate, err := f.svc.SubmitRequest(ctx, support.RequestInput{
		UserID: f.owner, Category: domain.SupportCategoryCall,
		Message: "  " + requestSentinel + "  ", IdempotencyKey: "request-key-1",
	})
	if err != nil || duplicate {
		t.Fatalf("SubmitRequest = %v, %v, %v", view, duplicate, err)
	}
	if view.Message != requestSentinel || !view.HasMessage || !strings.HasPrefix(view.ReceiptReference, "SR-") {
		t.Fatalf("request view = %+v", view)
	}
	again, duplicate, err := f.svc.SubmitRequest(ctx, support.RequestInput{
		UserID: f.owner, Category: domain.SupportCategoryCall,
		Message: requestSentinel, IdempotencyKey: "request-key-1",
	})
	if err != nil || !duplicate || again.ID != view.ID || again.ReceiptReference != view.ReceiptReference {
		t.Fatalf("duplicate SubmitRequest = %+v, %v, %v", again, duplicate, err)
	}
	empty, duplicate, err := f.svc.SubmitRequest(ctx, support.RequestInput{
		UserID: f.owner, Category: domain.SupportCategoryOther, IdempotencyKey: "request-key-2",
	})
	if err != nil || duplicate || empty.Message != "" || empty.HasMessage {
		t.Fatalf("optional empty message = %+v, %v, %v", empty, duplicate, err)
	}

	owned, err := f.svc.Requests(ctx, f.owner)
	if err != nil || len(owned) != 2 {
		t.Fatalf("owner requests = %+v, %v", owned, err)
	}
	byID := map[string]support.RequestView{}
	for _, request := range owned {
		byID[request.ID] = request
	}
	if byID[view.ID].Message != requestSentinel || byID[empty.ID].Message != "" {
		t.Fatalf("owner request messages = %+v", owned)
	}
	other, err := f.svc.Requests(ctx, f.agent)
	if err != nil || len(other) != 0 {
		t.Fatalf("other user's requests = %+v, %v", other, err)
	}

	for name, input := range map[string]support.RequestInput{
		"missing user":      {Category: domain.SupportCategoryCall, IdempotencyKey: "bad-1"},
		"bad category":      {UserID: f.owner, Category: "health", IdempotencyKey: "bad-2"},
		"too long message":  {UserID: f.owner, Category: domain.SupportCategoryCall, Message: strings.Repeat("a", domain.SupportMessageMaxRunes+1), IdempotencyKey: "bad-3"},
		"control character": {UserID: f.owner, Category: domain.SupportCategoryCall, Message: "bad\x00text", IdempotencyKey: "bad-4"},
		"missing key":       {UserID: f.owner, Category: domain.SupportCategoryCall},
		"long key":          {UserID: f.owner, Category: domain.SupportCategoryCall, IdempotencyKey: strings.Repeat("k", domain.SupportIdempotencyKeyMaxSize+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := f.svc.SubmitRequest(ctx, input); !errors.Is(err, ports.ErrInvalidInput) {
				t.Fatalf("SubmitRequest error = %v, want invalid input", err)
			}
		})
	}
	if len(f.store.requests) != 2 {
		t.Fatalf("invalid inputs created requests: %d", len(f.store.requests))
	}
}

func TestSupportRequestStaffQueueGrantAuditAndNoContentLeak(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	created, _, err := f.svc.SubmitRequest(ctx, support.RequestInput{
		UserID: f.owner, Category: domain.SupportCategoryCredits,
		Message: requestSentinel, IdempotencyKey: "queue-key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.store.owners[domain.SupportSubjectSupportRequest+":"+created.ID] = f.owner

	queue, next, err := f.svc.Queue(ctx, f.agent, 50, "")
	if err != nil || next != "" || len(queue) != 1 || queue[0].ID != created.ID || !queue[0].HasMessage {
		t.Fatalf("queue = %+v, %q, %v", queue, next, err)
	}
	queueJSON, err := json.Marshal(queue)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(queueJSON), requestSentinel) {
		t.Fatalf("queue leaked message content: %s", queueJSON)
	}
	if _, _, err := f.svc.Queue(ctx, f.owner, 50, ""); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff queue error = %v", err)
	}
	metadata, err := f.svc.QueueRequest(ctx, f.agent, created.ID)
	if err != nil || metadata.ID != created.ID || !metadata.HasMessage {
		t.Fatalf("queue metadata = %+v, %v", metadata, err)
	}
	if _, err := f.svc.QueueRequest(ctx, f.agent, "missing-request"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("missing request error = %v", err)
	}

	// Content requires a scoped, expiring grant for the support_request subject.
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("message read without grant error = %v", err)
	}
	for name, input := range map[string]support.GrantInput{
		"metadata scope for request": {ActorID: f.admin, OperatorID: f.agent, SubjectType: domain.SupportSubjectSupportRequest, SubjectID: created.ID, Scope: domain.SupportScopeMetadata, TicketRef: "ticket-1", Reason: "synthetic", ExpiresAt: f.now.Add(30 * time.Minute)},
		"message scope for call":     {ActorID: f.admin, OperatorID: f.agent, SubjectType: domain.SupportSubjectCallRequest, SubjectID: "request-1", Scope: domain.SupportScopeMessage, TicketRef: "ticket-1", Reason: "synthetic", ExpiresAt: f.now.Add(30 * time.Minute)},
	} {
		if _, err := f.svc.CreateGrant(ctx, input); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s error = %v, want invalid input", name, err)
		}
	}
	grant := f.grant(t, f.admin, f.agent, domain.SupportSubjectSupportRequest, created.ID, domain.SupportScopeMessage)
	message, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID)
	if err != nil || message.Message != requestSentinel || !message.HasMessage {
		t.Fatalf("message read = %+v, %v", message, err)
	}
	if _, err := f.svc.QueueRequestMessage(ctx, f.owner, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff message read error = %v", err)
	}
	// The message cannot be reached through a grant for a different request.
	other, _, err := f.svc.SubmitRequest(ctx, support.RequestInput{
		UserID: f.owner, Category: domain.SupportCategoryOther, Message: "other", IdempotencyKey: "queue-key-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.store.owners[domain.SupportSubjectSupportRequest+":"+other.ID] = f.owner
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, other.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("cross-request message read error = %v", err)
	}

	// Expiry and revocation both remove access.
	f.now = f.now.Add(time.Hour)
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("expired grant message read error = %v", err)
	}
	revoked := f.grant(t, f.admin, f.agent, domain.SupportSubjectSupportRequest, created.ID, domain.SupportScopeMessage)
	if err := f.svc.RevokeGrant(ctx, f.admin, revoked.ID, string(f.admin), "synthetic revoke"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("revoked grant message read error = %v", err)
	}

	// A failed audit append fails the allowed and denied reads closed.
	active := f.grant(t, f.admin, f.agent, domain.SupportSubjectSupportRequest, created.ID, domain.SupportScopeMessage)
	f.store.failAudit = true
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID); err == nil {
		t.Fatal("message read succeeded while audit append failed")
	}
	if _, _, err := f.svc.Queue(ctx, f.agent, 50, ""); err == nil {
		t.Fatal("queue read succeeded while audit append failed")
	}
	f.store.failAudit = false
	if _, err := f.svc.QueueRequestMessage(ctx, f.agent, created.ID); err != nil {
		t.Fatalf("message read after audit recovery = %v", err)
	}

	auditJSON, err := json.Marshal(f.store.audit)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(auditJSON), requestSentinel) {
		t.Fatalf("audit leaked message content: %s", auditJSON)
	}
	foundAllowed, foundDenied := false, false
	for _, event := range f.store.audit {
		if event.Action == "support.request.message.read" && event.Outcome == "allowed" && event.GrantID == active.ID {
			foundAllowed = true
			if event.Metadata["message_present"] != true {
				t.Errorf("message audit metadata = %+v", event.Metadata)
			}
		}
		if event.Action == "support.request.message.read" && event.Outcome == "denied" {
			foundDenied = true
		}
	}
	if !foundAllowed || !foundDenied {
		t.Fatalf("message allowed/denied audit missing: allowed=%v denied=%v", foundAllowed, foundDenied)
	}
	if grant.ID == "" {
		t.Fatal("grant id missing")
	}
}

func TestSupportRequestOperatorIntakeAndStatusActions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)

	recorded, duplicate, err := f.svc.RecordOperatorRequest(ctx, support.OperatorRequestInput{
		ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryPrivacy,
		Message: "  " + requestSentinel + "  ", Source: domain.SupportRequestSourceEmail,
		Evidence: "message-id-reference-1", IdempotencyKey: "mail-key-1",
	})
	if err != nil || duplicate || recorded.ID == "" || recorded.HasMessage != true {
		t.Fatalf("operator intake = %+v, %v, %v", recorded, duplicate, err)
	}
	stored := f.store.requests[recorded.ID]
	if stored.Source != domain.SupportRequestSourceEmail || stored.SourceEvidence != "message-id-reference-1" ||
		stored.Message != requestSentinel {
		t.Fatalf("stored request = %+v", stored)
	}
	again, duplicate, err := f.svc.RecordOperatorRequest(ctx, support.OperatorRequestInput{
		ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryPrivacy,
		Message: requestSentinel, Source: domain.SupportRequestSourceEmail,
		Evidence: "message-id-reference-1", IdempotencyKey: "mail-key-1",
	})
	if err != nil || !duplicate || again.ID != recorded.ID {
		t.Fatalf("duplicate operator intake = %+v, %v, %v", again, duplicate, err)
	}
	if _, _, err := f.svc.RecordOperatorRequest(ctx, support.OperatorRequestInput{
		ActorID: f.owner, UserID: f.owner, Category: domain.SupportCategoryPrivacy,
		Source: domain.SupportRequestSourceEmail, Evidence: "evidence", IdempotencyKey: "mail-key-2",
	}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-operator intake error = %v", err)
	}
	for name, input := range map[string]support.OperatorRequestInput{
		"account source":   {ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryCall, Source: domain.SupportRequestSourceAccount, Evidence: "e", IdempotencyKey: "bad-mail-1"},
		"missing evidence": {ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryCall, Source: domain.SupportRequestSourcePost, IdempotencyKey: "bad-mail-2"},
		"unknown target":   {ActorID: f.agent, UserID: "missing-user", Category: domain.SupportCategoryCall, Source: domain.SupportRequestSourcePost, Evidence: "e", IdempotencyKey: "bad-mail-3"},
	} {
		if _, _, err := f.svc.RecordOperatorRequest(ctx, input); name == "unknown target" {
			if !errors.Is(err, ports.ErrNotFound) {
				t.Errorf("%s error = %v, want not found", name, err)
			}
		} else if !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s error = %v, want invalid input", name, err)
		}
	}

	updated, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	})
	if err != nil || updated.Status != domain.SupportRequestStatusUnderReview {
		t.Fatalf("under review = %+v, %v", updated, err)
	}
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonHandled,
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("invalid reason error = %v", err)
	}
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.owner, RequestID: recorded.ID, Status: domain.SupportRequestStatusResolved,
		ReasonCode: domain.SupportReasonHandled,
	}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-operator status error = %v", err)
	}
	updated, err = f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusResolved,
		ReasonCode: domain.SupportReasonHandled,
	})
	if err != nil || updated.Status != domain.SupportRequestStatusResolved {
		t.Fatalf("resolved = %+v, %v", updated, err)
	}
	updated, err = f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusClosed,
		ReasonCode: domain.SupportReasonDuplicate,
	})
	if err != nil || updated.Status != domain.SupportRequestStatusClosed || updated.ClosedAt == nil {
		t.Fatalf("closed = %+v, %v", updated, err)
	}
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("invalid transition error = %v", err)
	}
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: "missing-request", Status: domain.SupportRequestStatusResolved,
		ReasonCode: domain.SupportReasonHandled,
	}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("missing request status error = %v", err)
	}

	actions := map[string]bool{}
	for _, event := range f.store.events {
		actions[event.Action] = true
		if strings.Contains(event.ReasonCode, requestSentinel) || strings.Contains(event.Actor, requestSentinel) {
			t.Fatalf("request event leaked content: %+v", event)
		}
	}
	for _, want := range []string{"recorded", "status_changed"} {
		if !actions[want] {
			t.Errorf("missing request event %q", want)
		}
	}
	auditJSON, _ := json.Marshal(f.store.audit)
	if strings.Contains(string(auditJSON), requestSentinel) {
		t.Fatalf("audit leaked message content: %s", auditJSON)
	}
}

func TestSupportWriteAuditIsAtomicAndDuplicateRetriesAreAudited(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	input := support.OperatorRequestInput{
		ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryCall,
		Message: "atomic sentinel", Source: domain.SupportRequestSourceEmail,
		Evidence: "mail-ref-atomic", IdempotencyKey: "atomic-key-1",
	}
	f.store.failAudit = true
	if _, _, err := f.svc.RecordOperatorRequest(ctx, input); err == nil {
		t.Fatal("operator intake succeeded while audit append failed")
	}
	if len(f.store.requests) != 0 || len(f.store.events) != 0 {
		t.Fatalf("audit failure left a committed request/event: requests=%d events=%d", len(f.store.requests), len(f.store.events))
	}
	f.store.failAudit = false
	recorded, duplicate, err := f.svc.RecordOperatorRequest(ctx, input)
	if err != nil || duplicate {
		t.Fatalf("intake after audit recovery = %+v, %v, %v", recorded, duplicate, err)
	}
	intakeAudits := func() int {
		count := 0
		for _, event := range f.store.audit {
			if event.Action == "support.request.intake" && event.Outcome == "allowed" {
				count++
			}
		}
		return count
	}
	if got := intakeAudits(); got != 1 {
		t.Fatalf("intake audit rows = %d, want 1", got)
	}
	again, duplicate, err := f.svc.RecordOperatorRequest(ctx, input)
	if err != nil || !duplicate || again.ID != recorded.ID {
		t.Fatalf("duplicate retry = %+v, %v, %v", again, duplicate, err)
	}
	if got := intakeAudits(); got != 2 {
		t.Fatalf("duplicate retry audit rows = %d, want 2", got)
	}
	adminInput := input
	adminInput.ActorID = f.admin
	second, duplicate, err := f.svc.RecordOperatorRequest(ctx, adminInput)
	if err != nil || !duplicate || second.ID != recorded.ID {
		t.Fatalf("second-operator duplicate = %+v, %v, %v", second, duplicate, err)
	}
	if got := intakeAudits(); got != 3 {
		t.Fatalf("second-operator duplicate audit rows = %d, want 3", got)
	}

	f.store.failAudit = true
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); err == nil {
		t.Fatal("status action succeeded while audit append failed")
	}
	if got := f.store.requests[recorded.ID].Status; got != domain.SupportRequestStatusReceived {
		t.Fatalf("audit failure committed status %q", got)
	}
	f.store.failAudit = false
	updated, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	})
	if err != nil || updated.Status != domain.SupportRequestStatusUnderReview {
		t.Fatalf("status retry after audit recovery = %+v, %v", updated, err)
	}
	statusAudits := 0
	for _, event := range f.store.audit {
		if event.Action == "support.request.status" && event.Outcome == "allowed" {
			statusAudits++
		}
	}
	if statusAudits != 1 {
		t.Fatalf("status audit rows = %d, want 1", statusAudits)
	}
}

func TestSupportWriteMetricsEmitAllowedIntakeAndStatus(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	registry := metrics.NewRegistry()
	f.svc.Metrics = registry
	input := support.OperatorRequestInput{
		ActorID: f.agent, UserID: f.owner, Category: domain.SupportCategoryCall,
		Source: domain.SupportRequestSourceEmail, Evidence: "metric-ref",
		IdempotencyKey: "metric-key-1",
	}
	recorded, duplicate, err := f.svc.RecordOperatorRequest(ctx, input)
	if err != nil || duplicate {
		t.Fatalf("operator intake = %+v, %v, %v", recorded, duplicate, err)
	}
	if _, duplicate, err := f.svc.RecordOperatorRequest(ctx, input); err != nil || !duplicate {
		t.Fatalf("duplicate intake = %v, %v", duplicate, err)
	}
	f.store.failAudit = true
	failedInput := input
	failedInput.IdempotencyKey = "metric-key-failed"
	if _, _, err := f.svc.RecordOperatorRequest(ctx, failedInput); err == nil {
		t.Fatal("intake succeeded while audit failed")
	}
	f.store.failAudit = false
	if _, err := f.svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: f.agent, RequestID: recorded.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); err != nil {
		t.Fatalf("status action: %v", err)
	}
	deniedInput := input
	deniedInput.ActorID = f.owner
	deniedInput.IdempotencyKey = "metric-key-denied"
	if _, _, err := f.svc.RecordOperatorRequest(ctx, deniedInput); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-operator intake error = %v", err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_support_access_total{result="allowed"} 3`,
		`insteadly_support_access_total{result="denied"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	for _, forbidden := range []string{string(f.agent), string(f.owner), "metric-ref"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("metrics leaked %q: %s", forbidden, out)
		}
	}
}
