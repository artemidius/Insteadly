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
	ctx := context.Background()
	requests := &support.Service{Store: f.store, Now: func() time.Time { return f.now }}
	if _, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: f.user.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SENTINEL_RETENTION_SUPPORT", IdempotencyKey: "retention-support-1",
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassSupportRequests); err != nil || n != 1 {
		t.Fatalf("support request count = %d, %v", n, err)
	}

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
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportRequests {
			proof = step.State == domain.DeletionStepRetained && step.RowsRetained == 1
		}
	}
	if !proof {
		t.Fatalf("support_request retained proof missing: %+v", steps)
	}
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassSupportRequests); err != nil || n != 1 {
		t.Fatalf("support request was purged = %d, %v", n, err)
	}
}
