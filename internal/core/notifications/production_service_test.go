package notifications_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	emailfake "github.com/artemidius/insteadly/internal/adapters/email/fake"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/notifications"
)

const serviceVersionedPolicyJSON = `{
  "version": "service-approved-1",
  "templates_version": "service-templates-1",
  "confirmation_catalog_version": "service-confirmations-1",
  "defaults": {"call_outcomes": {"email": true, "in_app": true}, "credit_expiry": {"email": true, "in_app": true}},
  "categories": {
    "call_outcome": {"classification": "optional_service", "template_version": "tpl-call", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expired": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_received": {"classification": "required_confirmation", "template_version": "tpl-withdrawal", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_status": {"classification": "required_confirmation", "template_version": "tpl-withdrawal", "channel_defaults": {"email": true, "in_app": true}}
  },
  "templates": {
    "call_outcome": {"version": "tpl-call", "subject": "Synthetic approved call update", "text": "Synthetic call wording {{app_origin}}/app/requests {{unsubscribe_url}}"},
    "credit_expiring": {"version": "tpl-credit", "subject": "Synthetic approved credit reminder", "text": "Synthetic credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "credit_expired": {"version": "tpl-credit", "subject": "Synthetic approved credit expired", "text": "Synthetic credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "withdrawal_received": {"version": "tpl-withdrawal", "subject": "Synthetic approved withdrawal received", "text": "Synthetic withdrawal receipt wording."},
    "withdrawal_status": {"version": "tpl-withdrawal", "subject": "Synthetic approved withdrawal status", "text": "Synthetic withdrawal status wording."}
  }
}`

func versionedPolicy(t *testing.T) notifications.Policy {
	t.Helper()
	policy, err := notifications.ParsePolicy([]byte(serviceVersionedPolicyJSON))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	return policy
}

func TestOptionalUnsubscribeLinkOneClickAndQueuedMailCancellation(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-optional-token", "optional-token@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-optional-token", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	sent := sender.Sent()
	if len(sent) != 1 {
		t.Fatalf("sent = %d, want 1", len(sent))
	}
	msg := sent[0]
	if msg.Subject != "Synthetic approved call update" || !strings.Contains(msg.Text, "https://app.example.test/app/requests") {
		t.Fatalf("approved wording not rendered: %+v", msg)
	}
	header := msg.Headers["List-Unsubscribe"]
	if msg.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || !strings.HasPrefix(header, "<") || !strings.HasSuffix(header, ">") {
		t.Fatalf("List-Unsubscribe headers = %+v", msg.Headers)
	}
	parsed, err := url.Parse(strings.TrimSuffix(strings.TrimPrefix(header, "<"), ">"))
	if err != nil || parsed.Path != "/unsubscribe" {
		t.Fatalf("unsubscribe URL = %q, err=%v", header, err)
	}
	token := parsed.Query().Get("token")
	if token == "" {
		t.Fatal("unsubscribe URL has no token")
	}
	if strings.Contains(token, string(user.ID)) || strings.Contains(token, "optional-token@example.test") {
		t.Fatal("unsubscribe token leaks a raw identifier")
	}
	if !strings.Contains(msg.Text, parsed.String()) {
		t.Fatal("template did not render the approved unsubscribe link")
	}
	if _, err := h.svc.Unsubscribe(ctx, token+"x"); err == nil {
		t.Fatal("tampered token accepted")
	}

	// A second queued row for the same optional category is cancelled by the one-click
	// preference change, and a later event no longer selects the email channel.
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-optional-token-2", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	status, _ := h.svc.Status(ctx)
	if status.Pending == 0 {
		t.Fatalf("expected a queued email before unsubscribe: %+v", status)
	}
	kind, err := h.svc.Unsubscribe(ctx, token)
	if err != nil || kind != domain.NotificationCallOutcome {
		t.Fatalf("unsubscribe kind=%q err=%v", kind, err)
	}
	prefs, err := h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prefs.Preference.CallOutcomesEmail {
		t.Fatal("one-click unsubscribe did not turn email off")
	}
	status, _ = h.svc.Status(ctx)
	if status.Email[domain.EmailCancelled] == 0 {
		t.Fatalf("one-click unsubscribe did not cancel queued mail: %+v", status.Email)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-optional-token-3", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("unsubscribed category still emailed: calls=%d", sender.Calls())
	}

	// A required confirmation has no unsubscribe token.
	if _, err := h.svc.UnsubscribeToken(user.ID, domain.NotificationWithdrawalReceived); !errors.Is(err, notifications.ErrNotUnsubscribable) {
		t.Fatalf("required category token error = %v", err)
	}
}

func TestRequiredConfirmationUsesApprovedChannelsAndFixedDedupe(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-required-confirmation", "required-confirmation@example.test")
	// Preferences switch both optional categories off; the required confirmation ignores
	// them and uses the approved channel defaults.
	h.setPreference(user.ID, false, false, false, false)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	occurred := h.now.Add(time.Second)
	h.source.withdrawalIn = []domain.WithdrawalNotificationFact{{
		RequestID: "withdrawal-1", UserID: user.ID, OccurredAt: occurred, Status: domain.WithdrawalReceived,
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	sent := sender.Sent()
	if len(sent) != 1 {
		t.Fatalf("required confirmation sent = %d, want 1", len(sent))
	}
	if sent[0].Subject != "Synthetic approved withdrawal received" || sent[0].Headers["List-Unsubscribe"] != "" {
		t.Fatalf("required confirmation = %+v", sent[0])
	}
	// The same committed fact is not duplicated by a repeated sweep.
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("required confirmation duplicated: calls=%d", sender.Calls())
	}
	// A later terminal status emits one status confirmation, and a changed/replayed
	// status for the same request cannot duplicate it.
	closed := h.now.Add(time.Second)
	h.source.withdrawalDone = []domain.WithdrawalNotificationFact{{
		RequestID: "withdrawal-1", UserID: user.ID, OccurredAt: closed, Status: domain.WithdrawalRejected,
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 2 {
		t.Fatalf("status confirmation calls = %d, want 2", sender.Calls())
	}
	h.source.withdrawalDone = append(h.source.withdrawalDone, domain.WithdrawalNotificationFact{
		RequestID: "withdrawal-1", UserID: user.ID, OccurredAt: closed.Add(time.Second), Status: domain.WithdrawalRefunded,
	})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 2 {
		t.Fatalf("later status change duplicated confirmation: calls=%d", sender.Calls())
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 2 {
		t.Fatalf("in-app confirmations = %+v err=%v", page, err)
	}
}
