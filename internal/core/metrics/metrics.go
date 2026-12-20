// Package metrics is a small in-repo Prometheus text registry for Stage 5B. It has no
// external dependency and only fixed, low-cardinality label sets are accepted. It is
// best-effort observability, never a billing or audit record.
package metrics

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type family struct {
	name   string
	help   string
	kind   string
	labels []string
}

var families = []family{
	{"insteadly_http_requests_total", "HTTP requests by route class and status class.", "counter", []string{"class", "status_class"}},
	{"insteadly_call_attempts_total", "Call attempts by terminal status.", "counter", []string{"status"}},
	{"insteadly_call_requests_completed_total", "Completed call requests by outcome.", "counter", []string{"outcome"}},
	{"insteadly_notification_events_total", "Notification events by kind.", "counter", []string{"kind"}},
	{"insteadly_email_deliveries_total", "Email delivery results by kind.", "counter", []string{"kind", "result"}},
	{"insteadly_email_outbox_pending", "Pending email outbox rows.", "gauge", nil},
	{"insteadly_email_outbox_oldest_age_seconds", "Oldest pending email age in seconds.", "gauge", nil},
	{"insteadly_credit_expiry_total", "Credit expiry events.", "counter", nil},
	{"insteadly_translation_pending_age_seconds", "Oldest pending translation age in seconds.", "gauge", nil},
	{"insteadly_retention_jobs_total", "Retention job results.", "counter", []string{"result"}},
	{"insteadly_deletion_jobs_total", "Account-deletion job results.", "counter", []string{"result"}},
	{"insteadly_support_access_total", "Support access results.", "counter", []string{"result"}},
	{"insteadly_payment_events_total", "Payment events by type and result.", "counter", []string{"type", "result"}},
	{"insteadly_purchases_needs_review", "Purchases needing review.", "gauge", nil},
	{"insteadly_backup_last_success_timestamp_seconds", "Unix timestamp of the last successful backup marker, or 0 when absent.", "gauge", nil},
	{"insteadly_backup_age_seconds", "Age in seconds of the last successful backup marker.", "gauge", nil},
}

var familyByName = func() map[string]family {
	out := make(map[string]family, len(families))
	for _, f := range families {
		out[f.name] = f
	}
	return out
}()

// Registry is safe for concurrent use.
type Registry struct {
	mu     sync.Mutex
	series map[string]map[string]float64
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{series: map[string]map[string]float64{}}
}

func labelKey(f family, labels map[string]string) (string, bool) {
	if len(labels) != len(f.labels) {
		return "", false
	}
	parts := make([]string, 0, len(f.labels))
	for _, name := range f.labels {
		value, ok := labels[name]
		if !ok || value == "" || len(value) > 64 {
			return "", false
		}
		if strings.ContainsAny(value, "\"\\\n\r") {
			return "", false
		}
		parts = append(parts, name+"="+value)
	}
	return strings.Join(parts, ","), true
}

func (r *Registry) write(name string, labels map[string]string, delta float64, set bool) {
	if r == nil {
		return
	}
	f, ok := familyByName[name]
	if !ok {
		return
	}
	key, ok := labelKey(f, labels)
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	byKey := r.series[name]
	if byKey == nil {
		byKey = map[string]float64{}
		r.series[name] = byKey
	}
	if set {
		byKey[key] = delta
	} else {
		byKey[key] += delta
	}
}

// Inc adds one to a counter/gauge series. Unknown names or labels are ignored.
func (r *Registry) Inc(name string, labels map[string]string) { r.write(name, labels, 1, false) }

// Add adds delta to a series. Unknown names or labels are ignored.
func (r *Registry) Add(name string, labels map[string]string, delta float64) {
	r.write(name, labels, delta, false)
}

// Set assigns a gauge/counter series value. Unknown names or labels are ignored.
func (r *Registry) Set(name string, labels map[string]string, value float64) {
	r.write(name, labels, value, true)
}

// Render writes Prometheus text exposition.
func (r *Registry) Render(w io.Writer) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, f := range families {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", f.name, f.help, f.name, f.kind)
		byKey := r.series[f.name]
		keys := make([]string, 0, len(byKey))
		for key := range byKey {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			labels := ""
			if key != "" {
				pairs := strings.Split(key, ",")
				parts := make([]string, 0, len(pairs))
				for _, pair := range pairs {
					name, value, _ := strings.Cut(pair, "=")
					parts = append(parts, name+"=\""+value+"\"")
				}
				labels = "{" + strings.Join(parts, ",") + "}"
			}
			fmt.Fprintf(w, "%s%s %g\n", f.name, labels, byKey[key])
		}
	}
}

// Handler serves the registry on a separate listener. It never adds request metrics.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		r.Render(w)
	})
}
