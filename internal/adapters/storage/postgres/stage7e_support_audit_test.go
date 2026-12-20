//go:build postgres

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

func TestStage7ESupportAuditOwnerSurvivesRequestDeletionForProofAndExport(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	owner := pgTestUser(t, store, "pg-sra-owner", "pg-sra-owner@example.test")
	admin := pgTestUser(t, store, "pg-sra-admin", "pg-sra-admin@example.test")
	agent := pgTestUser(t, store, "pg-sra-agent", "pg-sra-agent@example.test")
	svc := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour, Now: func() time.Time { return now }}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: admin.ID,
		Role: domain.SupportRolePrivacyAdmin, Actor: string(admin.ID), Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: agent.ID,
		Role: domain.SupportRoleSupportAgent, Actor: string(admin.ID), Reason: "synthetic staff"}); err != nil {
		t.Fatal(err)
	}
	const sentinel = "PG_SRA_SENTINEL_MESSAGE"
	created, _, err := svc.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryPrivacy,
		Message: sentinel, IdempotencyKey: "pg-sra-key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateGrant(ctx, support.GrantInput{
		ActorID: admin.ID, OperatorID: agent.ID, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: created.ID, Scope: domain.SupportScopeMessage, TicketRef: "ticket-pg-sra",
		Reason: "synthetic support audit grant", ExpiresAt: now.Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueRequestMessage(ctx, agent.ID, created.ID); err != nil {
		t.Fatal(err)
	}

	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `DELETE FROM support_requests WHERE id=$1`, created.ID); err != nil {
		t.Fatalf("delete support request row: %v", err)
	}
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

	policy, err := dataprivacy.ParsePolicy([]byte(pgStage5BPolicy))
	if err != nil {
		t.Fatal(err)
	}
	policy.Export.IncludeSupportAuditSummaries = true
	privacy := &dataprivacy.Service{
		Store: store, Policy: policy, Support: store, Auth: store, Identity: store,
		Notifications: store, Now: func() time.Time { return now },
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

func TestStage7ESupportRequestDeletionChoiceRemovesRowsButKeepsEvents(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	owner := pgTestUser(t, store, "pg-srd-owner", "pg-srd-owner@example.test")
	requests := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour, Now: func() time.Time { return now }}
	_, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: owner.ID, Category: domain.SupportCategoryPrivacy,
		Message: "PG_SRD_SENTINEL_MESSAGE", IdempotencyKey: "pg-srd-key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.ListSupportRequestEventsForUser(ctx, owner.ID, 100)
	if err != nil || len(events) != 1 {
		t.Fatalf("support request events = %d, %v", len(events), err)
	}
	policy, err := dataprivacy.ParsePolicy([]byte(pgStage5BPolicy))
	if err != nil {
		t.Fatal(err)
	}
	policy.Retention.SupportRequestsRetain = false
	privacy := &dataprivacy.Service{
		Store: store, Policy: policy, Support: store, Auth: store, Identity: store,
		Notifications: store, Now: func() time.Time { return now },
		Gate: &dataprivacy.ProductionGate{
			PolicyVersion: policy.Version, TermsVersion: "synthetic-terms-final-1",
			PrivacyVersion: "synthetic-privacy-final-1", DeletionConfirmation: dataprivacy.DeletionConfirmationNone,
		},
	}
	if _, err := store.CreateOrGetDeletionRequest(ctx, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := privacy.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	if n, err := store.CountUserClass(ctx, owner.ID, domain.DataClassSupportRequests); err != nil || n != 0 {
		t.Fatalf("support request rows after deletion = %d, %v", n, err)
	}
	if rows, err := store.ListSupportRequestsForUser(ctx, owner.ID, 10); err != nil || len(rows) != 0 {
		t.Fatalf("deleted support request rows = %d, %v", len(rows), err)
	}
	after, err := store.ListSupportRequestEventsForUser(ctx, owner.ID, 100)
	if err != nil || len(after) != len(events) {
		t.Fatalf("support request events after deletion = %d, %v", len(after), err)
	}
	req, steps, err := privacy.DeletionStatus(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s", req.DataState)
	}
	foundDelete, foundAudit := false, false
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportRequests {
			foundDelete = step.State == domain.DeletionStepDone && step.RowsDeleted == 1
		}
		if step.DataClass == domain.DataClassSupportAudit {
			foundAudit = step.State == domain.DeletionStepRetained && step.RowsRetained >= len(events)
		}
	}
	if !foundDelete || !foundAudit {
		t.Fatalf("deletion proof = %+v (delete=%v audit=%v)", steps, foundDelete, foundAudit)
	}
}
