package metrics

import (
	"bytes"
	"strings"
	"testing"
)

func TestRegistryOnlyFixedLowCardinalityLabels(t *testing.T) {
	r := NewRegistry()
	r.Inc("insteadly_http_requests_total", map[string]string{"class": "auth", "status_class": "2xx"})
	r.Inc("insteadly_http_requests_total", map[string]string{"class": "auth", "status_class": "2xx"})
	// Unknown family and extra/high-cardinality labels are ignored.
	r.Inc("insteadly_unknown", nil)
	r.Inc("insteadly_http_requests_total", map[string]string{"class": "user@example.test", "status_class": "2xx", "user_id": "x"})
	r.Set("insteadly_email_outbox_pending", nil, 3)
	var buf bytes.Buffer
	r.Render(&buf)
	out := buf.String()
	if !strings.Contains(out, `insteadly_http_requests_total{class="auth",status_class="2xx"} 2`) {
		t.Fatalf("render: %s", out)
	}
	if strings.Contains(out, "user@example.test") || strings.Contains(out, "user_id") || strings.Contains(out, "unknown") {
		t.Fatalf("unexpected high-cardinality label: %s", out)
	}
	if !strings.Contains(out, "# TYPE insteadly_email_outbox_pending gauge") {
		t.Errorf("missing family metadata: %s", out)
	}
}
