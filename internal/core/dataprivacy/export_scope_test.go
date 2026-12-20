package dataprivacy

import (
	"context"
	"encoding/json"
	"testing"
)

func TestExportRecordsExplicitReviewedScopeChoices(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		scope ExportPolicy
	}{
		{"all excluded", ExportPolicy{}},
		{"all included", ExportPolicy{
			IncludeSupportAuditSummaries: true, IncludeSupportRequests: true,
			IncludeThirdPartySpeech: true,
		}},
		{"support requests only", ExportPolicy{IncludeSupportRequests: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.svc.Policy.Export = tc.scope
			data, _, err := f.svc.Export(ctx, f.user.ID)
			if err != nil {
				t.Fatal(err)
			}
			var document ExportDocument
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			if ExportFormatVersion != "3" || document.FormatVersion != ExportFormatVersion {
				t.Fatalf("format version = %q, constant = %q", document.FormatVersion, ExportFormatVersion)
			}
			if document.ExportScope.IncludeSupportAuditSummaries != tc.scope.IncludeSupportAuditSummaries ||
				document.ExportScope.IncludeSupportRequests != tc.scope.IncludeSupportRequests ||
				document.ExportScope.IncludeThirdPartySpeech != tc.scope.IncludeThirdPartySpeech {
				t.Fatalf("export scope = %+v, want %+v", document.ExportScope, tc.scope)
			}
		})
	}
}
