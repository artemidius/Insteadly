package local

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

const localSupportAuditPolicy = `{
  "version": "synthetic-local-support-audit-1",
  "retention": {
    "transcript_segments": {"mode": "record_expiry"},
    "call_health": {"period": "P30D"},
    "notifications": {"period": "P30D"},
    "email_suppressions": {"period": "P30D"},
    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
    "data_rights_records": {"period": "P365D"},
    "support_request": {"retain": true},
    "support_audit": {"retain": true},
    "financial_records": {"purge": false}
  },
  "export": {"include_support_audit_summaries": true, "include_support_requests": false, "include_third_party_speech": false}
}`

func TestLocalSupportAuditOwnerSurvivesRequestDeletionForProofAndExport(t *testing.T) {
	ctx := context.Background()
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	owner, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "local-sra-owner", Email: "local-sra-owner@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "local-sra-admin", Email: "local-sra-admin@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "local-sra-agent", Email: "local-sra-agent@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour, Now: func() time.Time { return now }}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: admin.ID,
		Role: domain.SupportRolePrivacyAdmin, Actor: string(admin.ID), Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: agent.ID,
		Role: domain.SupportRoleSupportAgent, Actor: string(admin.ID), Reason: "synthetic staff"}); err != nil {
		t.Fatal(err)
	}
	const sentinel = "LOCAL_SRA_SENTINEL_MESSAGE"
	created, _, err := svc.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryPrivacy,
		Message: sentinel, IdempotencyKey: "local-sra-key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateGrant(ctx, support.GrantInput{
		ActorID: admin.ID, OperatorID: agent.ID, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: created.ID, Scope: domain.SupportScopeMessage, TicketRef: "ticket-local-sra",
		Reason: "synthetic support audit grant", ExpiresAt: now.Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueRequestMessage(ctx, agent.ID, created.ID); err != nil {
		t.Fatal(err)
	}

	// Simulate a later approved request-row deletion while the append-only audit/event
	// files remain.
	store.supportMu.Lock()
	state, err := store.loadSupportState()
	if err != nil {
		store.supportMu.Unlock()
		t.Fatal(err)
	}
	delete(state.Requests, created.ID)
	if err := store.saveSupportState(state); err != nil {
		store.supportMu.Unlock()
		t.Fatal(err)
	}
	store.supportMu.Unlock()

	if resolved, err := store.ResolveSupportSubjectOwner(ctx, domain.SupportSubjectSupportRequest, created.ID); err != nil || resolved != owner.ID {
		t.Fatalf("owner resolution after request deletion = %q, %v", resolved, err)
	}
	events, err := store.ListSupportRequestEventsForUser(ctx, owner.ID, 100)
	if err != nil || len(events) != 1 {
		t.Fatalf("request events after deletion = %d, %v", len(events), err)
	}
	rows, err := store.ListOperatorAuditForUser(ctx, owner.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	messageRead, grantCreate := false, false
	for _, row := range rows {
		if row.Action == "support.request.message.read" && row.Outcome == "allowed" {
			messageRead = true
		}
		if row.Action == "support.grant.create" && row.SubjectID == created.ID {
			grantCreate = true
		}
	}
	if !messageRead || !grantCreate {
		t.Fatalf("operator audit rows lost after request deletion: message_read=%v grant_create=%v rows=%+v", messageRead, grantCreate, rows)
	}

	policy, err := dataprivacy.ParsePolicy([]byte(localSupportAuditPolicy))
	if err != nil {
		t.Fatal(err)
	}
	privacy := &dataprivacy.Service{
		Store: store, Policy: policy, Support: store, Auth: store, Identity: store,
		Now: func() time.Time { return now },
	}
	data, _, err := privacy.Export(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	if !strings.Contains(body, "support.request.message.read") || !strings.Contains(body, "support.grant.create") {
		t.Fatalf("owner export lost support-request operator audit after request deletion: %s", body)
	}
	if strings.Contains(body, sentinel) {
		t.Fatal("export included support message content without the approved export scope")
	}

	expectedAudit := len(rows) + len(events)
	if _, err := store.CreateOrGetDeletionRequest(ctx, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := privacy.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	req, steps, err := privacy.DeletionStatus(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s", req.DataState)
	}
	proof := false
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportAudit {
			proof = step.State == domain.DeletionStepRetained && step.RowsRetained == expectedAudit
		}
	}
	if !proof {
		t.Fatalf("support_audit proof omitted operator audit or request events (want %d rows): %+v", expectedAudit, steps)
	}
	afterRows, err := store.ListOperatorAuditForUser(ctx, owner.ID, 100)
	if err != nil || len(afterRows) != len(rows) {
		t.Fatalf("operator audit rows after deletion = %d, %v (want %d)", len(afterRows), err, len(rows))
	}
}
