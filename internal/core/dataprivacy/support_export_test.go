package dataprivacy

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

func TestExportIncludesOwnSupportRequestsOnlyWhenApproved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	requests := &support.Service{Store: f.store, Now: func() time.Time { return f.now }}
	own, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: f.user.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SENTINEL_SUPPORT_EXPORT", IdempotencyKey: "export-support-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := requests.SubmitRequest(ctx, support.RequestInput{
		UserID: f.other.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SENTINEL_OTHER_SUPPORT_EXPORT", IdempotencyKey: "export-support-2",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The conservative default excludes support requests from the owner export.
	data, _, err := f.svc.Export(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SENTINEL_SUPPORT_EXPORT") || strings.Contains(string(data), own.ReceiptReference) {
		t.Fatalf("default export included support request content: %s", data)
	}
	if !strings.Contains(string(data), `"format_version": "2"`) {
		t.Fatalf("export format version = %s", data)
	}

	// Only the explicit reviewed scope choice adds the owner's own requests.
	f.svc.Policy.Export.IncludeSupportRequests = true
	data, _, err = f.svc.Export(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{"SENTINEL_SUPPORT_EXPORT", own.ReceiptReference, `"support_requests"`} {
		if !strings.Contains(body, want) {
			t.Errorf("approved export missing %q", want)
		}
	}
	for _, forbidden := range []string{"SENTINEL_OTHER_SUPPORT_EXPORT", other.ReceiptReference} {
		if strings.Contains(body, forbidden) {
			t.Errorf("approved export leaked other user's support request %q", forbidden)
		}
	}

	// Support-request event history is retained support audit and follows the existing
	// content-free audit-summaries export scope choice.
	f.svc.Policy.Export.IncludeSupportAuditSummaries = true
	data, _, err = f.svc.Export(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	var document ExportDocument
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range document.SupportAudit {
		if event.Action == "submitted" && event.SubjectType == domain.SupportSubjectSupportRequest &&
			event.ActorRole == "owner" {
			found = true
		}
	}
	if !found {
		t.Fatalf("export support audit summaries missing request event: %+v", document.SupportAudit)
	}
}
