package dataprivacy

import (
	"context"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

func TestSupportRequestClassIsRetainedWithProofAndNotPurged(t *testing.T) {
	f := newFixture(t)
	f.svc.Gate = &ProductionGate{
		PolicyVersion: f.svc.Policy.Version, TermsVersion: "synthetic-terms-final-1",
		PrivacyVersion: "synthetic-privacy-final-1", DeletionConfirmation: DeletionConfirmationNone,
	}
	ctx := context.Background()
	requests := &support.Service{Store: f.store, Now: func() time.Time { return f.now }}
	created, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: f.user.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SENTINEL_RETENTION_SUPPORT", IdempotencyKey: "retention-support-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := requests.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: domain.UserID("privacy-admin"), RequestID: created.ID,
		Status: domain.SupportRequestStatusUnderReview, ReasonCode: domain.SupportReasonTriage,
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassSupportRequests); err != nil || n != 1 {
		t.Fatalf("support request count = %d, %v", n, err)
	}

	requestEvents, err := f.store.ListSupportRequestEventsForUser(ctx, f.user.ID, 100000)
	if err != nil || len(requestEvents) != 2 {
		t.Fatalf("support request events = %d, %v", len(requestEvents), err)
	}
	operatorAudit, err := f.store.ListOperatorAuditForUser(ctx, f.user.ID, 100000)
	if err != nil {
		t.Fatal(err)
	}
	expectedSupportAudit := len(operatorAudit) + len(requestEvents)

	plan, err := f.svc.Plan(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, class := range plan.Classes {
		if class.Class == domain.DataClassSupportRequests {
			found = true
			if class.Action != "retain" {
				t.Fatalf("support request plan = %+v, want retain without an approved period", class)
			}
		}
	}
	if !found {
		t.Fatal("support_request class missing from retention plan")
	}

	if _, err := f.store.CreateOrGetDeletionRequest(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteIdentityDeletion(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	req, steps, err := f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s", req.DataState)
	}
	proof := false
	supportAuditProof := false
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportRequests {
			proof = step.State == domain.DeletionStepRetained && step.RowsRetained == 1
		}
		if step.DataClass == domain.DataClassSupportAudit {
			supportAuditProof = step.State == domain.DeletionStepRetained &&
				step.RowsRetained == expectedSupportAudit
		}
	}
	if !proof {
		t.Fatalf("support_request retained proof missing: %+v", steps)
	}
	if !supportAuditProof {
		t.Fatalf("support audit proof does not include request events (want %d rows): %+v", expectedSupportAudit, steps)
	}
	afterEvents, err := f.store.ListSupportRequestEventsForUser(ctx, f.user.ID, 100000)
	if err != nil || len(afterEvents) != len(requestEvents) {
		t.Fatalf("support request events after deletion = %d, %v", len(afterEvents), err)
	}
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassSupportRequests); err != nil || n != 1 {
		t.Fatalf("support request was purged = %d, %v", n, err)
	}
}

func TestSupportRequestAccountDeletionChoiceDeletesRowsButRetainsAudit(t *testing.T) {
	f := newFixture(t)
	f.svc.Policy.Retention.SupportRequestsRetain = false
	f.svc.Gate = &ProductionGate{
		PolicyVersion: f.svc.Policy.Version, TermsVersion: "synthetic-terms-final-1",
		PrivacyVersion: "synthetic-privacy-final-1", DeletionConfirmation: DeletionConfirmationNone,
	}
	ctx := context.Background()
	requests := &support.Service{Store: f.store, Now: func() time.Time { return f.now }}
	created, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: f.user.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SENTINEL_DELETED_SUPPORT_REQUEST", IdempotencyKey: "delete-support-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := requests.UpdateRequestStatus(ctx, support.RequestStatusInput{
		ActorID: domain.UserID("privacy-admin"), RequestID: created.ID,
		Status: domain.SupportRequestStatusClosed, ReasonCode: domain.SupportReasonWithdrawn,
	}); err != nil {
		t.Fatal(err)
	}
	requestEvents, err := f.store.ListSupportRequestEventsForUser(ctx, f.user.ID, 100000)
	if err != nil || len(requestEvents) != 2 {
		t.Fatalf("support request events = %d, %v", len(requestEvents), err)
	}
	operatorAudit, err := f.store.ListOperatorAuditForUser(ctx, f.user.ID, 100000)
	if err != nil {
		t.Fatal(err)
	}
	expectedAudit := len(operatorAudit) + len(requestEvents)
	if _, err := f.store.CreateOrGetDeletionRequest(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteIdentityDeletion(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	req, steps, err := f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s", req.DataState)
	}
	deleted, auditRetained := false, false
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportRequests {
			deleted = step.State == domain.DeletionStepDone && step.RowsDeleted == 1
		}
		if step.DataClass == domain.DataClassSupportAudit {
			auditRetained = step.State == domain.DeletionStepRetained && step.RowsRetained == expectedAudit
		}
	}
	if !deleted {
		t.Fatalf("support_request deletion proof missing: %+v", steps)
	}
	if !auditRetained {
		t.Fatalf("support_audit proof did not retain request event history: %+v", steps)
	}
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassSupportRequests); err != nil || n != 0 {
		t.Fatalf("support request rows after deletion = %d, %v", n, err)
	}
	afterEvents, err := f.store.ListSupportRequestEventsForUser(ctx, f.user.ID, 100000)
	if err != nil || len(afterEvents) != len(requestEvents) {
		t.Fatalf("support request events after deletion = %d, %v", len(afterEvents), err)
	}
}
