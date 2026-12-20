package notifications_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	emailfake "github.com/artemidius/insteadly/internal/adapters/email/fake"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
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
  },
  "confirmation_catalog": {
    "version": "service-confirmations-1",
    "confirmations": [
      {"trigger": "withdrawal_received", "kind": "withdrawal_received"},
      {"trigger": "withdrawal_status", "status": "refunded", "kind": "withdrawal_status"},
      {"trigger": "withdrawal_status", "status": "rejected", "kind": "withdrawal_status"},
      {"trigger": "withdrawal_status", "status": "closed_no_refund", "kind": "withdrawal_status"}
    ]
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

func mixedCreditPolicy(t *testing.T) notifications.Policy {
	t.Helper()
	body := strings.Replace(serviceVersionedPolicyJSON,
		`"credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}}`,
		`"credit_expiring": {"classification": "required_confirmation", "template_version": "tpl-credit-required", "channel_defaults": {"email": true, "in_app": true}}`, 1)
	body = strings.Replace(body,
		`"credit_expired": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}}`,
		`"credit_expired": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": false, "in_app": true}}`, 1)
	body = strings.Replace(body,
		`"credit_expiring": {"version": "tpl-credit", "subject": "Synthetic approved credit reminder", "text": "Synthetic credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"}`,
		`"credit_expiring": {"version": "tpl-credit-required", "subject": "Synthetic required credit reminder", "text": "Synthetic required credit wording."}`, 1)
	policy, err := notifications.ParsePolicy([]byte(body))
	if err != nil {
		t.Fatalf("ParsePolicy mixed credit: %v", err)
	}
	return policy
}

func TestMixedCreditClassificationsAndUnsubscribeStayPerKind(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	h.svc.Policy = mixedCreditPolicy(t)
	h.svc.Policy.ReminderLead = 24 * time.Hour
	h.svc.Expiry = &fakeExpiry{}
	h.svc.ExpiryInterval = time.Minute
	user := h.verifiedUser("uid-mixed-credit", "mixed-credit@example.test")
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	expires := h.now.Add(24 * time.Hour)
	h.source.expFacts = []domain.CreditExpiryFact{{
		LedgerEntryID: "ledger-expired", LotID: "lot-expired", UserID: user.ID,
		ExpiresAt: expires, Credits: 1, OccurredAt: h.now.Add(time.Second),
	}}
	h.source.reminders = []domain.CreditReminderFact{{
		LotID: "lot-expiring", UserID: user.ID, ExpiresAt: expires, Available: 1,
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// The required expiring category follows its approved email default; the optional
	// expired category follows its own approved default (email off).
	sent := sender.Sent()
	if len(sent) != 1 || sent[0].Subject != "Synthetic required credit reminder" {
		t.Fatalf("mixed credit sent = %+v", sent)
	}
	prefs, err := h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	byKind := map[domain.NotificationKind]notifications.CategoryPreference{}
	for _, category := range prefs.Categories {
		byKind[domain.NotificationKind(category.Kind)] = category
	}
	if byKind[domain.NotificationCreditExpiring].Classification != string(notifications.RequiredConfirmation) ||
		!byKind[domain.NotificationCreditExpiring].Email ||
		byKind[domain.NotificationCreditExpired].Classification != string(notifications.OptionalService) ||
		byKind[domain.NotificationCreditExpired].Email {
		t.Fatalf("mixed credit categories = %+v", prefs.Categories)
	}
	if _, err := h.svc.UnsubscribeToken(user.ID, domain.NotificationCreditExpiring); !errors.Is(err, notifications.ErrNotUnsubscribable) {
		t.Fatalf("required credit expiring token error = %v", err)
	}
	token, err := h.svc.UnsubscribeToken(user.ID, domain.NotificationCreditExpired)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Unsubscribe(ctx, token); err != nil {
		t.Fatal(err)
	}
	prefs, err = h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range prefs.Categories {
		switch domain.NotificationKind(category.Kind) {
		case domain.NotificationCreditExpiring:
			if !category.Email {
				t.Fatal("unsubscribing expired turned off the required expiring category")
			}
		case domain.NotificationCreditExpired:
			if category.Email {
				t.Fatal("unsubscribing expired did not turn it off")
			}
		}
	}
}

func optionalWithdrawalPolicy(t *testing.T) notifications.Policy {
	t.Helper()
	body := strings.Replace(serviceVersionedPolicyJSON,
		`"withdrawal_received": {"classification": "required_confirmation", "template_version": "tpl-withdrawal", "channel_defaults": {"email": true, "in_app": true}}`,
		`"withdrawal_received": {"classification": "optional_service", "template_version": "tpl-withdrawal-optional", "channel_defaults": {"email": true, "in_app": true}}`, 1)
	body = strings.Replace(body,
		`"withdrawal_received": {"version": "tpl-withdrawal", "subject": "Synthetic approved withdrawal received", "text": "Synthetic withdrawal receipt wording."}`,
		`"withdrawal_received": {"version": "tpl-withdrawal-optional", "subject": "Synthetic optional withdrawal received", "text": "Synthetic optional withdrawal wording {{unsubscribe_url}}"}`, 1)
	policy, err := notifications.ParsePolicy([]byte(body))
	if err != nil {
		t.Fatalf("ParsePolicy optional withdrawal: %v", err)
	}
	return policy
}

func TestGenericPreferencesManageNewOptionalAndRequiredCategories(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = optionalWithdrawalPolicy(t)
	user := h.verifiedUser("uid-generic-categories", "generic-categories@example.test")
	prefs, err := h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	byKind := func() map[domain.NotificationKind]notifications.CategoryPreference {
		got, err := h.svc.Preferences(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[domain.NotificationKind]notifications.CategoryPreference{}
		for _, category := range got.Categories {
			out[domain.NotificationKind(category.Kind)] = category
		}
		return out
	}
	if prefs.Categories == nil {
		t.Fatal("preferences did not expose categories")
	}
	// New optional category can be turned off, then back on (reversing an unsubscribe).
	if _, err := h.svc.SavePreference(ctx, user.ID, notifications.SavePreferenceInput{
		Locale: "en", Categories: []notifications.CategoryPreferenceInput{
			{Kind: string(domain.NotificationWithdrawalReceived), Email: false, InApp: true},
			// A required confirmation must ignore an attempted opt-out.
			{Kind: string(domain.NotificationWithdrawalStatus), Email: false, InApp: false},
		},
	}); err != nil {
		t.Fatal(err)
	}
	got := byKind()
	if got[domain.NotificationWithdrawalReceived].Email || !got[domain.NotificationWithdrawalReceived].InApp {
		t.Fatalf("optional new category preference = %+v", got[domain.NotificationWithdrawalReceived])
	}
	if !got[domain.NotificationWithdrawalStatus].Email || !got[domain.NotificationWithdrawalStatus].InApp ||
		got[domain.NotificationWithdrawalStatus].Classification != string(notifications.RequiredConfirmation) {
		t.Fatalf("required new category was made optional: %+v", got[domain.NotificationWithdrawalStatus])
	}
	token, err := h.svc.UnsubscribeToken(user.ID, domain.NotificationWithdrawalReceived)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Unsubscribe(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SavePreference(ctx, user.ID, notifications.SavePreferenceInput{
		Locale: "en", Categories: []notifications.CategoryPreferenceInput{
			{Kind: string(domain.NotificationWithdrawalReceived), Email: true, InApp: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if !byKind()[domain.NotificationWithdrawalReceived].Email {
		t.Fatal("optional category could not reverse an unsubscribe")
	}
	if _, err := h.svc.UnsubscribeToken(user.ID, domain.NotificationWithdrawalStatus); !errors.Is(err, notifications.ErrNotUnsubscribable) {
		t.Fatalf("required new category token error = %v", err)
	}
}

func policyWithoutReceived(t *testing.T) notifications.Policy {
	t.Helper()
	policy := versionedPolicy(t)
	delete(policy.Categories, domain.NotificationWithdrawalReceived)
	delete(policy.Templates, domain.NotificationWithdrawalReceived)
	entries := make([]notifications.Confirmation, 0, len(policy.Confirmations))
	for _, entry := range policy.Confirmations {
		if entry.Trigger != notifications.ConfirmationTriggerWithdrawalReceived {
			entries = append(entries, entry)
		}
	}
	policy.Confirmations = entries
	return policy
}

func TestConfirmationEnablementResetsAfterRemoveAndReAdd(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-remove-readd", "remove-readd@example.test")
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	first := domain.WithdrawalNotificationFact{RequestID: "withdrawal-before", UserID: user.ID,
		OccurredAt: h.now.Add(time.Second), Status: domain.WithdrawalReceived}
	h.source.withdrawalIn = []domain.WithdrawalNotificationFact{first}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 1 {
		t.Fatalf("before disable = %+v, %v", page, err)
	}

	h.svc.Policy = policyWithoutReceived(t)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// A withdrawal committed while the receipt category is disabled must never be
	// backfilled when the category is enabled again.
	h.source.withdrawalIn = append(h.source.withdrawalIn, domain.WithdrawalNotificationFact{
		RequestID: "withdrawal-disabled-period", UserID: user.ID,
		OccurredAt: h.now.Add(time.Second), Status: domain.WithdrawalReceived,
	})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = h.svc.List(ctx, user.ID, 50, "")
	if len(page.Notifications) != 1 {
		t.Fatalf("disabled trigger emitted: %+v", page.Notifications)
	}

	h.svc.Policy = versionedPolicy(t)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = h.svc.List(ctx, user.ID, 50, "")
	if len(page.Notifications) != 1 {
		t.Fatalf("re-enabled trigger backfilled the disabled period: %+v", page.Notifications)
	}
	h.source.withdrawalIn = append(h.source.withdrawalIn, domain.WithdrawalNotificationFact{
		RequestID: "withdrawal-after-reenable", UserID: user.ID,
		OccurredAt: h.now.Add(time.Second), Status: domain.WithdrawalReceived,
	})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = h.svc.List(ctx, user.ID, 50, "")
	if len(page.Notifications) != 2 {
		t.Fatalf("after re-enable = %+v", page.Notifications)
	}
	seen := map[string]bool{}
	for _, item := range page.Notifications {
		seen[item.SubjectID] = true
	}
	if !seen["withdrawal-before"] || !seen["withdrawal-after-reenable"] || seen["withdrawal-disabled-period"] {
		t.Fatalf("confirmation window set = %+v", seen)
	}
}

func TestStartEnablesWithdrawalWatermarkBeforeFirstTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = versionedPolicy(t)
	h.svc.Tick = time.Hour
	user := h.verifiedUser("uid-start-before-tick", "start-before-tick@example.test")
	h.svc.Start(ctx)
	defer func() { _ = h.svc.Close(context.Background()) }()
	h.source.withdrawalIn = []domain.WithdrawalNotificationFact{{
		RequestID: "withdrawal-before-first-tick", UserID: user.ID,
		OccurredAt: h.now.Add(time.Second), Status: domain.WithdrawalReceived,
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 1 || page.Notifications[0].SubjectID != "withdrawal-before-first-tick" {
		t.Fatalf("commit before first tick = %+v, %v", page, err)
	}
}

func refundedOnlyPolicy(t *testing.T) notifications.Policy {
	t.Helper()
	policy, err := notifications.ParsePolicy([]byte(`{
      "version": "catalog-refunded-1",
      "templates_version": "catalog-templates-1",
      "confirmation_catalog_version": "catalog-confirmations-1",
      "defaults": {"call_outcomes": {"email": false, "in_app": true}, "credit_expiry": {"email": false, "in_app": true}},
      "categories": {
        "call_outcome": {"classification": "optional_service", "template_version": "tpl-call", "channel_defaults": {"email": false, "in_app": true}},
        "credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": false, "in_app": true}},
        "credit_expired": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": false, "in_app": true}},
        "withdrawal_refunded": {"classification": "required_confirmation", "template_version": "tpl-refunded", "channel_defaults": {"email": true, "in_app": true}}
      },
      "templates": {
        "call_outcome": {"version": "tpl-call", "subject": "Synthetic call", "text": "Synthetic call {{app_origin}}/app/requests {{unsubscribe_url}}"},
        "credit_expiring": {"version": "tpl-credit", "subject": "Synthetic credit reminder", "text": "Synthetic credit {{app_origin}}/app/credits {{unsubscribe_url}}"},
        "credit_expired": {"version": "tpl-credit", "subject": "Synthetic credit expired", "text": "Synthetic credit {{app_origin}}/app/credits {{unsubscribe_url}}"},
        "withdrawal_refunded": {"version": "tpl-refunded", "subject": "Synthetic refunded confirmation", "text": "Synthetic rejected wording is never used for refunded."}
      },
      "confirmation_catalog": {
        "version": "catalog-confirmations-1",
        "confirmations": [
          {"trigger": "withdrawal_status", "status": "refunded", "kind": "withdrawal_refunded", "delay": "PT1H"}
        ]
      }
    }`))
	if err != nil {
		t.Fatalf("ParsePolicy refunded catalog: %v", err)
	}
	return policy
}

func TestApprovedCatalogSelectsStatusKindAndDelay(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	h.svc.Policy = refundedOnlyPolicy(t)
	user := h.verifiedUser("uid-catalog-status", "catalog-status@example.test")
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	rejectedAt := h.now.Add(time.Second)
	refundedAt := h.now.Add(2 * time.Second)
	h.source.withdrawalDone = []domain.WithdrawalNotificationFact{
		{RequestID: "withdrawal-rejected-not-approved", UserID: user.ID, OccurredAt: rejectedAt, Status: domain.WithdrawalRejected},
		{RequestID: "withdrawal-refunded", UserID: user.ID, OccurredAt: refundedAt, Status: domain.WithdrawalRefunded},
	}
	h.now = refundedAt.Add(time.Minute)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 0 {
		t.Fatalf("confirmation sent before approved delay: calls=%d", sender.Calls())
	}
	h.now = refundedAt.Add(time.Hour + time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	sent := sender.Sent()
	if len(sent) != 1 || sent[0].Subject != "Synthetic refunded confirmation" {
		t.Fatalf("status-specific confirmation = %+v", sent)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 1 ||
		page.Notifications[0].Kind != domain.NotificationWithdrawalRefunded ||
		page.Notifications[0].SubjectID != "withdrawal-refunded" {
		t.Fatalf("status-specific in-app = %+v, %v", page, err)
	}
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("catalog confirmation duplicated: calls=%d", sender.Calls())
	}
}

type feedbackBeforeMarkSender struct {
	fake  *emailfake.Sender
	apply func(string) error
}

func (s *feedbackBeforeMarkSender) Send(ctx context.Context, message ports.EmailMessage) (string, error) {
	id, err := s.fake.Send(ctx, message)
	if err == nil && s.apply != nil {
		if err := s.apply(id); err != nil {
			return "", err
		}
	}
	return id, err
}

func TestEarlySignedFeedbackIsAppliedAfterMarkEmailSent(t *testing.T) {
	ctx := context.Background()
	sender := &feedbackBeforeMarkSender{fake: emailfake.New()}
	h := newHarness(t, sender, 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-early-feedback", "early-feedback@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	sender.apply = func(providerID string) error {
		// Simulates a signed webhook arriving before MarkEmailSent stores the provider
		// id/recipient hash.
		return h.svc.ApplyEmailFeedback(ctx, providerID, "bounce")
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-early-feedback", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.fake.Sent()) != 1 {
		t.Fatalf("early feedback send = %d", len(sender.fake.Sent()))
	}
	hash := h.svc.RecipientHash(user.Email)
	if _, found, err := h.store.FindEmailSuppression(ctx, hash); err != nil || !found {
		t.Fatalf("early feedback suppression found=%v err=%v", found, err)
	}
	if _, found, err := h.store.GetPendingEmailFeedback(ctx, "fake:"+sender.fake.Sent()[0].IdempotencyKey); err != nil || found {
		t.Fatalf("pending feedback not cleared: found=%v err=%v", found, err)
	}
}

func TestFeedbackSuppressesQueuedMailForSameRecipient(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-queued-feedback", "queued-feedback@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-feedback-sent", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.Sent()) != 1 {
		t.Fatalf("sent = %d", len(sender.Sent()))
	}
	providerID := "fake:" + sender.Sent()[0].IdempotencyKey
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-feedback-queued", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	status, _ := h.svc.Status(ctx)
	if status.Email[domain.EmailPending] == 0 {
		t.Fatalf("expected queued mail before feedback: %+v", status.Email)
	}
	if err := h.svc.ApplyEmailFeedback(ctx, providerID, "bounce"); err != nil {
		t.Fatal(err)
	}
	status, _ = h.svc.Status(ctx)
	if status.Email[domain.EmailSuppressed] != 1 || status.Email[domain.EmailPending] != 0 {
		t.Fatalf("queued mail not suppressed by feedback: %+v", status.Email)
	}
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("queued mail was sent after bounce: calls=%d", sender.Calls())
	}
}

type syncFailOnceStore struct {
	ports.NotificationStore
	mu      sync.Mutex
	failOne bool
}

func (s *syncFailOnceStore) SyncSourceEnablement(ctx context.Context, marker, source string, enabled bool, now time.Time) error {
	s.mu.Lock()
	fail := s.failOne
	if fail {
		s.failOne = false
	}
	s.mu.Unlock()
	if fail {
		return errors.New("synthetic enablement sync failure")
	}
	return s.NotificationStore.SyncSourceEnablement(ctx, marker, source, enabled, now)
}

func TestExistingStoreCursorsAreAdoptedOnFirstEnablement(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = versionedPolicy(t)
	h.svc.Expiry = &fakeExpiry{}
	h.svc.ExpiryInterval = time.Minute
	user := h.verifiedUser("uid-adopt-cursors", "adopt-cursors@example.test")
	base := h.now
	for _, source := range []string{"call_outcome", "credit_expired", "withdrawal_received"} {
		if err := h.store.SetSourceWatermark(ctx, source, base, "predeploy-cursor"); err != nil {
			t.Fatal(err)
		}
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-since-last-sweep", UserID: user.ID,
		CompletedAt: base.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.source.expFacts = []domain.CreditExpiryFact{{
		LedgerEntryID: "ledger-since-last-sweep", LotID: "lot-since-last-sweep", UserID: user.ID,
		ExpiresAt: base.Add(24 * time.Hour), Credits: 1, OccurredAt: base.Add(time.Second),
	}}
	h.source.withdrawalIn = []domain.WithdrawalNotificationFact{{
		RequestID: "withdrawal-since-last-sweep", UserID: user.ID,
		OccurredAt: base.Add(time.Second), Status: domain.WithdrawalReceived,
	}}
	h.now = base.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range page.Notifications {
		seen[item.SubjectID] = true
	}
	for _, want := range []string{"request-since-last-sweep", "lot-since-last-sweep", "withdrawal-since-last-sweep"} {
		if !seen[want] {
			t.Fatalf("existing cursor adoption skipped %s: %+v", want, page.Notifications)
		}
	}
}

func TestStartSyncFailureRetriesWithStartTimestamp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = versionedPolicy(t)
	h.svc.Tick = time.Hour
	user := h.verifiedUser("uid-start-failure", "start-failure@example.test")
	startedAt := h.now
	h.svc.Store = &syncFailOnceStore{NotificationStore: h.store, failOne: true}
	h.svc.Start(ctx)
	defer func() { _ = h.svc.Close(context.Background()) }()
	h.source.withdrawalIn = []domain.WithdrawalNotificationFact{{
		RequestID: "withdrawal-after-failed-start-sync", UserID: user.ID,
		OccurredAt: startedAt.Add(time.Second), Status: domain.WithdrawalReceived,
	}}
	h.now = startedAt.Add(10 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 1 || page.Notifications[0].SubjectID != "withdrawal-after-failed-start-sync" {
		t.Fatalf("failed Start sync lost the startup window: %+v, %v", page, err)
	}
}

func TestPendingFeedbackPaginationProcessesBeyondFirstPage(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, emailfake.New(), 0)
	h.svc.Policy = versionedPolicy(t)
	user := h.verifiedUser("uid-feedback-pagination", "feedback-pagination@example.test")
	now := h.now
	var linkedID string
	for i := 0; i < 150; i++ {
		providerID := fmt.Sprintf("provider-%03d", i)
		if err := h.store.RecordPendingEmailFeedback(ctx, providerID, "bounce", now); err != nil {
			t.Fatal(err)
		}
		if i == 149 {
			linkedID = providerID
		}
	}
	if _, err := h.store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: "pagination-event", UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "pagination-request",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:pagination-request",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "test-worker", 10, 5)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	hash := h.svc.RecipientHash(user.Email)
	if err := h.store.MarkEmailSent(ctx, claimed[0].ID, "test-worker", linkedID, hash, now); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, found, err := h.store.FindEmailSuppression(ctx, hash); err != nil || !found {
		t.Fatalf("paginated pending feedback did not suppress: found=%v err=%v", found, err)
	}
	if _, found, err := h.store.GetPendingEmailFeedback(ctx, linkedID); err != nil || found {
		t.Fatalf("linked pending feedback not cleared: found=%v err=%v", found, err)
	}
	if _, found, err := h.store.GetPendingEmailFeedback(ctx, "provider-000"); err != nil || !found {
		t.Fatalf("unlinked pending feedback unexpectedly removed: found=%v err=%v", found, err)
	}
}
