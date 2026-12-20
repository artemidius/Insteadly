//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

func TestStage7ESupportRequestStoreServiceGrantAuditAndTriggers(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	current := now
	owner := pgTestUser(t, store, "pg-sr-owner", "pg-sr-owner@example.test")
	other := pgTestUser(t, store, "pg-sr-other", "pg-sr-other@example.test")
	admin := pgTestUser(t, store, "pg-sr-admin", "pg-sr-admin@example.test")
	agent := pgTestUser(t, store, "pg-sr-agent", "pg-sr-agent@example.test")
	svc := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour, Now: func() time.Time { return current }}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: admin.ID,
		Role: domain.SupportRolePrivacyAdmin, Actor: string(admin.ID), Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: agent.ID,
		Role: domain.SupportRoleSupportAgent, Actor: string(admin.ID), Reason: "synthetic staff"}); err != nil {
		t.Fatal(err)
	}

	const sentinel = "PG_SENTINEL_SUPPORT_MESSAGE"
	created, duplicate, err := svc.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryCall, Message: sentinel, IdempotencyKey: "pg-sr-key-1",
	})
	if err != nil || duplicate || !strings.HasPrefix(created.ReceiptReference, "SR-") {
		t.Fatalf("submit = %+v, %v, %v", created, duplicate, err)
	}
	if _, duplicate, err := svc.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryCall, Message: sentinel, IdempotencyKey: "pg-sr-key-1",
	}); err != nil || !duplicate {
		t.Fatalf("duplicate submit = %v, %v", duplicate, err)
	}
	owned, err := svc.Requests(ctx, owner.ID)
	if err != nil || len(owned) != 1 || owned[0].Message != sentinel {
		t.Fatalf("owner list = %+v, %v", owned, err)
	}
	if otherRequests, err := svc.Requests(ctx, other.ID); err != nil || len(otherRequests) != 0 {
		t.Fatalf("other user list = %+v, %v", otherRequests, err)
	}
	if n, err := store.CountUserClass(ctx, owner.ID, domain.DataClassSupportRequests); err != nil || n != 1 {
		t.Fatalf("support request class count = %d, %v", n, err)
	}

	queue, _, err := svc.Queue(ctx, agent.ID, 50, "")
	if err != nil || len(queue) != 1 || queue[0].ID != created.ID || !queue[0].HasMessage {
		t.Fatalf("queue = %+v, %v", queue, err)
	}
	if _, err := svc.QueueRequestMessage(ctx, agent.ID, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("message without grant error = %v", err)
	}
	grant, err := svc.CreateGrant(ctx, support.GrantInput{
		ActorID: admin.ID, OperatorID: agent.ID, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: created.ID, Scope: domain.SupportScopeMessage, TicketRef: "ticket-pg",
		Reason: "synthetic support message grant", ExpiresAt: now.Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	message, err := svc.QueueRequestMessage(ctx, agent.ID, created.ID)
	if err != nil || message.Message != sentinel || !message.HasMessage {
		t.Fatalf("message = %+v, %v", message, err)
	}
	ownerResolved, err := store.ResolveSupportSubjectOwner(ctx, domain.SupportSubjectSupportRequest, created.ID)
	if err != nil || ownerResolved != owner.ID {
		t.Fatalf("resolved owner = %q, %v", ownerResolved, err)
	}

	if _, err := svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: agent.ID, RequestID: created.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: agent.ID, RequestID: created.ID, Status: domain.SupportRequestStatusClosed,
		ReasonCode: domain.SupportReasonDuplicate,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: agent.ID, RequestID: created.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("invalid transition error = %v", err)
	}

	// Support-request events are append-only at the database level.
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var eventID string
	if err := conn.QueryRow(ctx, `SELECT id FROM support_request_events WHERE request_id=$1 ORDER BY created_at, id LIMIT 1`, created.ID).Scan(&eventID); err != nil {
		t.Fatalf("read request event: %v", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE support_request_events SET action='changed' WHERE id=$1`, eventID); err == nil {
		t.Fatal("support_request_events UPDATE was not rejected")
	}
	if _, err := conn.Exec(ctx, `DELETE FROM support_request_events WHERE id=$1`, eventID); err == nil {
		t.Fatal("support_request_events DELETE was not rejected")
	}
	var eventCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM support_request_events WHERE request_id=$1`, created.ID).Scan(&eventCount); err != nil || eventCount != 3 {
		t.Fatalf("event count = %d, %v", eventCount, err)
	}
	// The message length and grant subject/scope constraints are enforced by the DB.
	if _, err := conn.Exec(ctx, `UPDATE support_requests SET message=$2 WHERE id=$1`,
		created.ID, strings.Repeat("a", domain.SupportMessageMaxRunes+1)); err == nil {
		t.Fatal("oversized support message was accepted by the schema")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO support_access_grants
		(id, operator_user_id, subject_type, subject_id, scope, ticket_ref, reason, created_by_user_id, created_at, expires_at)
		VALUES ('bad-grant-scope', $1, 'support_request', $2, 'metadata', 't', 'r', $3, $4, $5)`,
		string(agent.ID), created.ID, string(admin.ID), now, now.Add(time.Hour)); err == nil {
		t.Fatal("metadata-scoped support_request grant was accepted by the schema")
	}

	// The append-only request event history is classified as support audit and remains
	// available to the proof/export paths.
	requestEvents, err := store.ListSupportRequestEventsForUser(ctx, owner.ID, 100)
	if err != nil || len(requestEvents) != 3 {
		t.Fatalf("support request event list = %d, %v", len(requestEvents), err)
	}

	// An audit insert failure rolls back the request/event and the status transition.
	if err := store.AppendOperatorAudit(ctx, domain.OperatorAuditEvent{
		ID: "pg-atomic-audit", OccurredAt: now, ActorKind: "staff", Action: "synthetic.atomic",
		Outcome: "allowed", ReasonCode: "synthetic",
	}); err != nil {
		t.Fatal(err)
	}
	atomicRequest := domain.SupportRequest{
		ID: "pg-atomic-request", UserID: owner.ID, ReceiptReference: "SR-pg-atomic-request",
		Category: domain.SupportCategoryCall, Message: "atomic", Source: domain.SupportRequestSourceAccount,
		Status: domain.SupportRequestStatusReceived, IdempotencyKey: "pg-atomic-key",
		CreatedAt: now, UpdatedAt: now, LastActor: string(owner.ID),
		LastReasonCode: domain.SupportReasonSubmitted,
	}
	atomicEvent := domain.SupportRequestEvent{
		ID: "pg-atomic-event", RequestID: atomicRequest.ID, UserID: owner.ID, Actor: string(owner.ID),
		ActorKind: "operator", Action: "recorded", ReasonCode: domain.SupportReasonOperatorIntake,
		CreatedAt: now,
	}
	if _, _, err := store.CreateSupportRequestWithAudit(ctx, atomicRequest, atomicEvent, domain.OperatorAuditEvent{
		ID: "pg-atomic-audit", OccurredAt: now, ActorKind: "operator", ActorUserID: agent.ID,
		ActorRole: domain.SupportRoleSupportAgent, Action: "support.request.intake",
		SubjectType: domain.SupportSubjectSupportRequest, Outcome: "allowed",
		ReasonCode: domain.SupportReasonOperatorIntake,
	}); err == nil {
		t.Fatal("operator audit failure did not roll back the support request")
	}
	if _, err := store.GetSupportRequestMetadata(ctx, atomicRequest.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("rolled-back request is readable: %v", err)
	}
	var atomicEvents int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM support_request_events WHERE request_id=$1`, atomicRequest.ID).Scan(&atomicEvents); err != nil || atomicEvents != 0 {
		t.Fatalf("rolled-back request events = %d, %v", atomicEvents, err)
	}

	// Duplicate operator intake retries still produce operator audit rows.
	intakeInput := support.OperatorRequestInput{
		ActorID: agent.ID, UserID: owner.ID, Category: domain.SupportCategoryCredits,
		Message: "mailbox message", Source: domain.SupportRequestSourceEmail,
		Evidence: "pg-mail-ref", IdempotencyKey: "pg-intake-1",
	}
	if _, duplicate, err := svc.RecordOperatorRequest(ctx, intakeInput); err != nil || duplicate {
		t.Fatalf("operator intake = %v, %v", duplicate, err)
	}
	if _, duplicate, err := svc.RecordOperatorRequest(ctx, intakeInput); err != nil || !duplicate {
		t.Fatalf("operator intake retry = %v, %v", duplicate, err)
	}
	intakeInput.ActorID = admin.ID
	if _, duplicate, err := svc.RecordOperatorRequest(ctx, intakeInput); err != nil || !duplicate {
		t.Fatalf("second operator intake retry = %v, %v", duplicate, err)
	}
	var intakeAuditRows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM operator_audit_events
		WHERE action='support.request.intake' AND outcome='allowed'`).Scan(&intakeAuditRows); err != nil || intakeAuditRows != 3 {
		t.Fatalf("operator intake audit rows = %d, %v", intakeAuditRows, err)
	}

	// A failed status audit leaves the prior status so the same action can be retried.
	retryRequest, _, err := svc.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryOther, IdempotencyKey: "pg-atomic-status-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendOperatorAudit(ctx, domain.OperatorAuditEvent{
		ID: "pg-atomic-status-audit", OccurredAt: now, ActorKind: "staff", Action: "synthetic.atomic",
		Outcome: "allowed", ReasonCode: "synthetic",
	}); err != nil {
		t.Fatal(err)
	}
	statusEvent := domain.SupportRequestEvent{
		ID: "pg-atomic-status-event", RequestID: retryRequest.ID, UserID: owner.ID,
		Actor: string(agent.ID), ActorKind: "operator", Action: "status_changed",
		ReasonCode: domain.SupportReasonTriage, CreatedAt: now,
	}
	if err := store.TransitionSupportRequestWithAudit(ctx, retryRequest.ID,
		[]string{domain.SupportRequestStatusReceived}, domain.SupportRequestStatusUnderReview,
		domain.SupportReasonTriage, string(agent.ID), now, nil, statusEvent,
		domain.OperatorAuditEvent{
			ID: "pg-atomic-status-audit", OccurredAt: now, ActorKind: "operator",
			ActorUserID: agent.ID, ActorRole: domain.SupportRoleSupportAgent,
			Action: "support.request.status", SubjectType: domain.SupportSubjectSupportRequest,
			SubjectID: retryRequest.ID, Outcome: "allowed", ReasonCode: domain.SupportReasonTriage,
		}); err == nil {
		t.Fatal("operator status audit failure did not roll back the transition")
	}
	afterFailedStatus, err := store.GetSupportRequestMetadata(ctx, retryRequest.ID)
	if err != nil || afterFailedStatus.Status != domain.SupportRequestStatusReceived {
		t.Fatalf("status after failed audit = %+v, %v", afterFailedStatus, err)
	}
	if _, err := svc.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: agent.ID, RequestID: retryRequest.ID, Status: domain.SupportRequestStatusUnderReview,
		ReasonCode: domain.SupportReasonTriage,
	}); err != nil {
		t.Fatalf("status retry after audit failure = %v", err)
	}
	afterRetry, err := store.GetSupportRequestMetadata(ctx, retryRequest.ID)
	if err != nil || afterRetry.Status != domain.SupportRequestStatusUnderReview {
		t.Fatalf("status after retry = %+v, %v", afterRetry, err)
	}

	// Audit rows exist, are content-free and resolve the support request owner for export.
	rows, _, err := store.ListOperatorAudit(ctx, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	allowed, denied := false, false
	for _, row := range rows {
		if row.Action == "support.request.message.read" && row.Outcome == "allowed" && row.GrantID == grant.ID {
			allowed = true
		}
		if row.Action == "support.request.message.read" && row.Outcome == "denied" {
			denied = true
		}
		for _, value := range row.Metadata {
			if text, ok := value.(string); ok && strings.Contains(text, sentinel) {
				t.Fatalf("audit metadata leaked message content: %+v", row.Metadata)
			}
		}
	}
	if !allowed || !denied {
		t.Fatalf("message audit rows: allowed=%v denied=%v", allowed, denied)
	}
	forUser, err := store.ListOperatorAuditForUser(ctx, owner.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range forUser {
		if row.SubjectType == domain.SupportSubjectSupportRequest && row.SubjectID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("owner support-request audit export rows missing: %+v", forUser)
	}

	// An expired grant cannot read content.
	current = now.Add(2 * time.Hour)
	if _, err := svc.QueueRequestMessage(ctx, agent.ID, created.ID); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("expired grant message read error = %v", err)
	}

	// The request event history is decoupled from the request row so a later approved
	// request deletion cannot remove retained audit.
	if _, err := conn.Exec(ctx, `DELETE FROM support_requests WHERE id=$1`, created.ID); err != nil {
		t.Fatalf("delete support request row: %v", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM support_request_events WHERE request_id=$1`, created.ID).Scan(&eventCount); err != nil || eventCount != 3 {
		t.Fatalf("request events after request deletion = %d, %v", eventCount, err)
	}
}
