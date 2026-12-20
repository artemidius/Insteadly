package notifications_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	emailfake "github.com/artemidius/insteadly/internal/adapters/email/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// fakeSource is a test-only notification fact source. Its facts are synthetic and it
// never reads or writes real health content.
type fakeSource struct {
	mu             sync.Mutex
	callFacts      []domain.CallOutcomeFact
	expFacts       []domain.CreditExpiryFact
	reminders      []domain.CreditReminderFact
	withdrawalIn   []domain.WithdrawalNotificationFact
	withdrawalDone []domain.WithdrawalNotificationFact
}

func (f *fakeSource) ListCompletedCallOutcomeFacts(_ context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CallOutcomeFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.CallOutcomeFact, 0)
	for _, fact := range f.callFacts {
		if fact.CompletedAt.After(until) {
			continue
		}
		if fact.CompletedAt.Before(afterAt) || (fact.CompletedAt.Equal(afterAt) && fact.RequestID <= afterID) {
			continue
		}
		out = append(out, fact)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeSource) ListCreditExpiryFacts(_ context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CreditExpiryFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.CreditExpiryFact, 0)
	for _, fact := range f.expFacts {
		if fact.OccurredAt.After(until) {
			continue
		}
		if fact.OccurredAt.Before(afterAt) || (fact.OccurredAt.Equal(afterAt) && fact.LedgerEntryID <= afterID) {
			continue
		}
		out = append(out, fact)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeSource) ListCreditReminderFacts(_ context.Context, now time.Time, lead time.Duration, limit int) ([]domain.CreditReminderFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.CreditReminderFact, 0)
	for _, fact := range f.reminders {
		if !fact.ExpiresAt.After(now) || fact.ExpiresAt.After(now.Add(lead)) || fact.Available <= 0 {
			continue
		}
		out = append(out, fact)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func filterWithdrawalFacts(facts []domain.WithdrawalNotificationFact, afterAt time.Time, afterID string, until time.Time, limit int) []domain.WithdrawalNotificationFact {
	out := make([]domain.WithdrawalNotificationFact, 0)
	for _, fact := range facts {
		if fact.OccurredAt.After(until) || fact.OccurredAt.Before(afterAt) ||
			(fact.OccurredAt.Equal(afterAt) && fact.RequestID <= afterID) {
			continue
		}
		out = append(out, fact)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

func (f *fakeSource) ListWithdrawalReceivedFacts(_ context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return filterWithdrawalFacts(f.withdrawalIn, afterAt, afterID, until, limit), nil
}

func (f *fakeSource) ListWithdrawalStatusFacts(_ context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return filterWithdrawalFacts(f.withdrawalDone, afterAt, afterID, until, limit), nil
}

func (f *fakeSource) addCall(fact domain.CallOutcomeFact) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callFacts = append(f.callFacts, fact)
}

type fakeExpiry struct {
	mu       sync.Mutex
	onExpire func()
	calls    int
}

func (f *fakeExpiry) ExpireDueAll(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.onExpire != nil {
		f.onExpire()
	}
	return 0, nil
}

func syntheticPolicy(lead time.Duration) notifications.Policy {
	return notifications.Policy{
		Version: "synthetic-test-policy-1",
		Defaults: notifications.Defaults{
			CallOutcomesEmail: false, CallOutcomesInApp: true,
			CreditExpiryEmail: false, CreditExpiryInApp: true,
		},
		ReminderLead: lead,
	}
}

type harness struct {
	t      *testing.T
	store  *local.Store
	source *fakeSource
	svc    *notifications.Service
	now    time.Time
	sender ports.EmailSender
}

func newHarness(t *testing.T, sender ports.EmailSender, lead time.Duration) *harness {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, store: store, source: &fakeSource{}, now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), sender: sender}
	h.svc = &notifications.Service{
		Store: store, Source: h.source, Auth: store, Sender: sender, Policy: syntheticPolicy(lead),
		EmailFrom: "noreply@example.test", HashKey: "synthetic-test-key", PublicOrigin: "https://app.example.test",
		ReviewedLocales: []string{"en"}, DefaultLocale: "en", Tick: time.Second,
		Now: func() time.Time { return h.now }, WorkerID: "test-worker",
	}
	return h
}

func (h *harness) verifiedUser(uid, email string) domain.User {
	h.t.Helper()
	user, _, err := h.store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: uid, Email: email, EmailVerified: true,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return user
}

func (h *harness) unverifiedUser(uid, email string) domain.User {
	h.t.Helper()
	user, _, err := h.store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: uid, Email: email, EmailVerified: false,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return user
}

func (h *harness) setPreference(userID domain.UserID, callEmail, callInApp, creditEmail, creditInApp bool) {
	h.t.Helper()
	if _, err := h.svc.SavePreference(context.Background(), userID, notifications.SavePreferenceInput{
		Locale: "en", CallOutcomesEmail: callEmail, CallOutcomesInApp: callInApp,
		CreditExpiryEmail: creditEmail, CreditExpiryInApp: creditInApp,
	}); err != nil {
		h.t.Fatal(err)
	}
}

func TestCallOutcomeExactOnceExclusionsAndNoBackfill(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 0)
	user := h.verifiedUser("uid-exact", "exact@example.test")
	// Initializing the watermark at enable time must not backfill history.
	h.source.addCall(domain.CallOutcomeFact{RequestID: "historical", UserID: user.ID,
		CompletedAt: h.now.Add(-time.Hour), Outcome: domain.NotifyOutcomeBooked})
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatalf("initial sweep: %v", err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 0 {
		t.Fatalf("historical backfill: %+v, %v", page, err)
	}

	first := h.now.Add(time.Second)
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-1", UserID: user.ID,
		CompletedAt: first, Outcome: domain.NotifyOutcomeBooked})
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-consumer", UserID: user.ID,
		CompletedAt: first.Add(time.Second), Outcome: domain.NotifyOutcomeAborted, AbortSource: "consumer"})
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-aborted", UserID: user.ID,
		CompletedAt: first.Add(2 * time.Second), Outcome: domain.NotifyOutcomeAborted, AbortSource: "practice"})
	h.now = first.Add(10 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	// A restart/rebuild over the same durable store and watermarks must not duplicate.
	h.svc = &notifications.Service{
		Store: h.store, Source: h.source, Auth: h.store, Policy: syntheticPolicy(0),
		ReviewedLocales: []string{"en"}, DefaultLocale: "en",
		Now: func() time.Time { return h.now }, WorkerID: "test-worker",
	}
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	page, err = h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 2 {
		t.Fatalf("notifications = %d, want 2 (booked + non-consumer aborted): %+v", len(page.Notifications), page.Notifications)
	}
	seen := map[string]bool{}
	for _, item := range page.Notifications {
		if seen[string(item.SubjectType)+":"+item.SubjectID] {
			t.Errorf("duplicate notification: %+v", item)
		}
		seen[string(item.SubjectType)+":"+item.SubjectID] = true
		if item.SubjectID == "request-consumer" {
			t.Errorf("consumer-aborted outcome emitted a notification")
		}
	}

	// Preference-suppressed events are still recorded once: a later duplicate insert is
	// a no-op, so enabling channels later cannot replay it.
	h.setPreference(user.ID, false, false, true, true)
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-opt-out", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = h.svc.List(ctx, user.ID, 50, "")
	if len(page.Notifications) != 2 {
		t.Fatalf("opt-out event created an in-app row: %d", len(page.Notifications))
	}
	created, err := h.store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-opt-out",
		Outcome: domain.NotifyOutcomeFailed, OccurredAt: h.now, CreatedAt: h.now,
		DedupeKey: "call_outcome:request-opt-out",
	}, ports.NotificationChannels{InApp: true})
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("preference-suppressed event was inserted a second time")
	}
}

func TestEmailPrefsRetriesAndBounceSuppression(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	user := h.verifiedUser("uid-email", "email@example.test")
	h.setPreference(user.ID, true, true, true, true)
	// First pass initializes the watermarks at enable time.
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatalf("initial run: %v", err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-email-1", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}
	sent := sender.Sent()
	if len(sent) != 1 {
		t.Fatalf("sent = %d, want 1", len(sent))
	}
	msg := sent[0]
	if msg.Recipient != user.Email {
		t.Fatalf("recipient = %q", msg.Recipient)
	}
	for _, forbidden := range []string{"request-email-1", "Synthetic", "practice", "doctor", "transcript"} {
		if strings.Contains(msg.Subject+msg.Text, forbidden) {
			t.Errorf("email contains forbidden content %q: %q", forbidden, msg.Subject+msg.Text)
		}
	}
	status, err := h.svc.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Email[domain.EmailSent] != 1 {
		t.Fatalf("status = %+v", status)
	}
	// Repeated ticks never duplicate the message.
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("sender calls = %d, want 1", sender.Calls())
	}
	// Bounce feedback maps the provider ID to a keyed suppression and blocks the next send.
	providerID := "fake:" + msg.IdempotencyKey
	if err := h.svc.ApplyEmailFeedback(ctx, providerID, "bounce"); err != nil {
		t.Fatalf("feedback: %v", err)
	}
	if _, found, err := h.store.FindEmailSuppression(ctx, h.svc.RecipientHash(user.Email)); err != nil || !found {
		t.Fatalf("suppression found=%v err=%v", found, err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-email-2", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sender.Calls() != 1 {
		t.Fatalf("suppressed recipient was emailed: calls=%d", sender.Calls())
	}
	if err := h.svc.ApplyEmailFeedback(ctx, "unknown-message-id", "complaint"); err != nil {
		t.Fatalf("unknown feedback must be safe: %v", err)
	}
}

type scriptedSender struct {
	mu       sync.Mutex
	calls    []ports.EmailMessage
	failures int
	failAll  bool
}

func (s *scriptedSender) Send(_ context.Context, m ports.EmailMessage) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, m)
	if s.failAll || s.failures > 0 {
		if s.failures > 0 {
			s.failures--
		}
		return "", &ports.EmailDeliveryError{Class: "temporary", Permanent: false}
	}
	return "provider:" + m.IdempotencyKey, nil
}

func (s *scriptedSender) callsCopy() []ports.EmailMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ports.EmailMessage(nil), s.calls...)
}

func TestEmailRetryBackoffLeaseRecoveryAndMaxAttempts(t *testing.T) {
	ctx := context.Background()
	sender := &scriptedSender{failures: 1}
	h := newHarness(t, sender, 0)
	user := h.verifiedUser("uid-retry", "retry@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-retry", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	status, _ := h.svc.Status(ctx)
	if status.Email[domain.EmailRetry] != 1 || status.Email[domain.EmailSent] != 0 {
		t.Fatalf("after failure status = %+v", status)
	}
	// The retry is not due until the one-minute backoff passes.
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.callsCopy()) != 1 {
		t.Fatal("retry fired before backoff")
	}
	h.now = h.now.Add(time.Minute + time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	calls := sender.callsCopy()
	if len(calls) != 2 {
		t.Fatalf("attempts = %d, want 2", len(calls))
	}
	if calls[0].IdempotencyKey != calls[1].IdempotencyKey {
		t.Fatalf("idempotency key changed across retries: %q vs %q", calls[0].IdempotencyKey, calls[1].IdempotencyKey)
	}
	status, _ = h.svc.Status(ctx)
	if status.Email[domain.EmailSent] != 1 {
		t.Fatalf("after retry status = %+v", status)
	}

	// Simulate a crash after claim: a sending row with an expired lease is reclaimed with
	// the same idempotency key and delivered.
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-crash", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.store.ClaimEmailOutbox(ctx, h.now, h.now.Add(time.Minute), "crashed-worker", 10, notifications.MaxAttempts)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	crashKey := claimed[0].ID
	h.now = h.now.Add(2 * time.Minute)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	all := sender.callsCopy()
	last := all[len(all)-1]
	if last.IdempotencyKey != crashKey {
		t.Fatalf("crash recovery idempotency key = %q, want %q", last.IdempotencyKey, crashKey)
	}

	// A permanently failing sender reaches the terminal failed state after max attempts.
	alwaysFailing := &scriptedSender{failAll: true}
	h.sender = alwaysFailing
	h.svc.Sender = alwaysFailing
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-max", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	for i := 0; i < notifications.MaxAttempts; i++ {
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatalf("max attempt run %d: %v", i, err)
		}
		h.now = h.now.Add(notifications.Backoff(i+1) + time.Second)
	}
	status, _ = h.svc.Status(ctx)
	if status.Email[domain.EmailFailed] != 1 {
		t.Fatalf("max-attempt status = %+v", status)
	}
}

func TestEmailNeverSentToUnverifiedOrOptedOutAccount(t *testing.T) {
	ctx := context.Background()
	sender := &scriptedSender{}
	h := newHarness(t, sender, 0)
	unverified := h.unverifiedUser("uid-unverified", "unverified@example.test")
	optedOut := h.verifiedUser("uid-optout", "optout@example.test")
	h.setPreference(unverified.ID, true, true, true, true)
	h.setPreference(optedOut.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-unverified", UserID: unverified.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-optedout", UserID: optedOut.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	// Turning the email channel off after the event was queued cancels the pending row.
	h.setPreference(optedOut.ID, false, true, false, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.callsCopy()) != 0 {
		t.Fatalf("emailed unverified/opted-out accounts: %d", len(sender.callsCopy()))
	}
	status, _ := h.svc.Status(ctx)
	if status.Email[domain.EmailSuppressed] != 1 || status.Email[domain.EmailCancelled] != 1 {
		t.Fatalf("status = %+v", status)
	}
}

func TestCreditExpiryRemindersPreferencesAndReviewedLocale(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 48*time.Hour)
	h.svc.Expiry = &fakeExpiry{}
	h.svc.ExpiryInterval = time.Minute
	user := h.verifiedUser("uid-credit", "credit@example.test")
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	expires := h.now.Add(24 * time.Hour)
	h.source.expFacts = []domain.CreditExpiryFact{
		{LedgerEntryID: "ledger-1", LotID: "lot-1", UserID: user.ID, ExpiresAt: expires, Credits: 2, OccurredAt: h.now.Add(time.Second)},
		{LedgerEntryID: "ledger-2", LotID: "lot-1", UserID: user.ID, ExpiresAt: expires, Credits: 2, OccurredAt: h.now.Add(2 * time.Second)},
	}
	h.source.reminders = []domain.CreditReminderFact{
		{LotID: "lot-1", UserID: user.ID, ExpiresAt: expires, Available: 1},
		{LotID: "lot-zero", UserID: user.ID, ExpiresAt: expires, Available: 0},
	}
	h.now = h.now.Add(3 * time.Second)
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 2 {
		t.Fatalf("credit notifications = %d, want one expired(lot-1) + one expiring(lot-1): %+v", len(page.Notifications), page.Notifications)
	}
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = h.svc.List(ctx, user.ID, 50, "")
	if len(page.Notifications) != 2 {
		t.Fatalf("repeated credit sweep duplicated events: %d", len(page.Notifications))
	}
	// A zero-availability lot never reminds.
	foundZero := false
	for _, item := range page.Notifications {
		if item.SubjectID == "lot-zero" {
			foundZero = true
		}
	}
	if foundZero {
		t.Fatal("zero-available lot reminded")
	}
	// Unknown locales fall back to the reviewed default.
	if _, err := h.svc.SavePreference(ctx, user.ID, notifications.SavePreferenceInput{Locale: "zz"}); err != nil {
		t.Fatal(err)
	}
	prefs, err := h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prefs.Preference.Locale != "en" {
		t.Fatalf("locale = %q, want reviewed fallback en", prefs.Preference.Locale)
	}
	// No lead means no reminders.
	noLead := newHarness(t, nil, 0)
	noLead.svc.Expiry = &fakeExpiry{}
	noLead.svc.ExpiryInterval = time.Minute
	user2 := noLead.verifiedUser("uid-no-lead", "nolead@example.test")
	if err := noLead.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	noLead.source.reminders = []domain.CreditReminderFact{{LotID: "lot-2", UserID: user2.ID, ExpiresAt: noLead.now.Add(time.Hour), Available: 1}}
	if err := noLead.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = noLead.svc.List(ctx, user2.ID, 50, "")
	if len(page.Notifications) != 0 {
		t.Fatalf("reminder emitted without a reviewed lead: %+v", page.Notifications)
	}
}

func TestCreditSweepsAreGatedByExpiryInterval(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 48*time.Hour)
	user := h.verifiedUser("uid-gated", "gated@example.test")
	// A fake expiry exists but the interval is off: no expiry fact or reminder may be
	// derived even though source facts and a reviewed reminder lead exist.
	h.svc.Expiry = &fakeExpiry{}
	h.svc.ExpiryInterval = 0
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.expFacts = []domain.CreditExpiryFact{{
		LedgerEntryID: "gated-ledger", LotID: "gated-lot", UserID: user.ID,
		ExpiresAt: h.now.Add(-time.Hour), Credits: 1, OccurredAt: h.now.Add(time.Second),
	}}
	h.source.reminders = []domain.CreditReminderFact{{
		LotID: "gated-reminder", UserID: user.ID, ExpiresAt: h.now.Add(24 * time.Hour), Available: 1,
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SweepFacts(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 0 {
		t.Fatalf("expiry interval off derived credit notifications: %+v", page.Notifications)
	}
	if calls := h.svc.Expiry.(*fakeExpiry).calls; calls != 0 {
		t.Fatalf("ExpireDueAll called %d times with interval off", calls)
	}
}

func TestFirstEnableInitializesWatermarksBeforeExpiryAndSkipsPreEnableLots(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 48*time.Hour)
	user := h.verifiedUser("uid-first-enable", "first-enable@example.test")
	expiry := &fakeExpiry{}
	h.svc.Expiry = expiry
	h.svc.ExpiryInterval = time.Minute
	enableTime := h.now
	expiry.onExpire = func() {
		// Watermarks must exist at enablement time before the first ExpireDueAll runs.
		for _, source := range []string{"call_outcome", "credit_expired", "credit_expiry_enabled"} {
			wm, ok, err := h.store.GetSourceWatermark(ctx, source)
			if err != nil || !ok || !wm.At.Equal(enableTime) {
				t.Errorf("watermark %s before first expiry = %+v, ok=%v, err=%v", source, wm, ok, err)
			}
		}
		// This materializes an expiry entry for a lot that expired before enablement,
		// exactly as ExpireDueAll would for historical due lots.
		h.source.expFacts = append(h.source.expFacts, domain.CreditExpiryFact{
			LedgerEntryID: "pre-enable-ledger", LotID: "pre-enable-lot", UserID: user.ID,
			ExpiresAt: enableTime.Add(-time.Hour), Credits: 3, OccurredAt: enableTime,
		})
	}
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 0 {
		t.Fatalf("pre-enable expired lot became a notification: %+v", page.Notifications)
	}
	// A lot that expires after enablement still produces its own event on a later pass.
	h.source.expFacts = append(h.source.expFacts, domain.CreditExpiryFact{
		LedgerEntryID: "post-enable-ledger", LotID: "post-enable-lot", UserID: user.ID,
		ExpiresAt: enableTime.Add(24 * time.Hour), Credits: 2, OccurredAt: enableTime.Add(time.Second),
	})
	h.now = enableTime.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	page, err = h.svc.List(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 1 || page.Notifications[0].SubjectID != "post-enable-lot" {
		t.Fatalf("post-enable expiry notifications = %+v", page.Notifications)
	}
}

func TestPreferenceStoreRoundTripAndIdempotentRead(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 0)
	user := h.verifiedUser("uid-pref", "pref@example.test")
	prefs, err := h.svc.Preferences(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !prefs.Preference.CallOutcomesInApp || !prefs.Preference.CreditExpiryInApp || prefs.Preference.CallOutcomesEmail {
		t.Fatalf("policy defaults not used: %+v", prefs.Preference)
	}
	if prefs.EmailAvailable {
		t.Fatal("email must be unavailable without a sender")
	}
	saved, err := h.svc.SavePreference(ctx, user.ID, notifications.SavePreferenceInput{
		Locale: "en", CallOutcomesEmail: true, CallOutcomesInApp: false, CreditExpiryEmail: true, CreditExpiryInApp: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.CallOutcomesEmail || saved.CallOutcomesInApp {
		t.Fatalf("saved = %+v", saved)
	}
	page, err := h.svc.List(ctx, user.ID, 50, "")
	if err != nil || len(page.Notifications) != 0 {
		t.Fatalf("list = %+v, %v", page, err)
	}
}

func TestStatusErrorClassAndBackoffBounds(t *testing.T) {
	if notifications.Backoff(1) != time.Minute {
		t.Errorf("first backoff = %v", notifications.Backoff(1))
	}
	if notifications.Backoff(2) != 2*time.Minute {
		t.Errorf("second backoff = %v", notifications.Backoff(2))
	}
	if notifications.Backoff(100) != 6*time.Hour {
		t.Errorf("capped backoff = %v", notifications.Backoff(100))
	}
	if class := ports.EmailErrorClass(&ports.EmailDeliveryError{Class: "rate_limited"}); class != "rate_limited" {
		t.Errorf("class = %q", class)
	}
	if class := ports.EmailErrorClass(errors.New("provider body with address")); class != "delivery_failed" {
		t.Errorf("unclassified error leaked body: %q", class)
	}
}

func TestMetricsEmitEventsEmailDeliveriesAndOutboxAge(t *testing.T) {
	ctx := context.Background()
	sender := emailfake.New()
	h := newHarness(t, sender, 0)
	registry := metrics.NewRegistry()
	h.svc.Metrics = registry
	user := h.verifiedUser("uid-metrics", "metrics@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-metrics", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_notification_events_total{kind="call_outcome"} 1`,
		`insteadly_email_deliveries_total{kind="call_outcome",result="sent"} 1`,
		"insteadly_email_outbox_pending 0",
		"insteadly_email_outbox_oldest_age_seconds 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	for _, forbidden := range []string{"metrics@example.test", "request-metrics", "uid-metrics"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("metrics leaked %q", forbidden)
		}
	}
}

func TestMetricsEmitCreditExpiryCount(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil, 48*time.Hour)
	registry := metrics.NewRegistry()
	h.svc.Metrics = registry
	h.svc.Expiry = &fakeExpiry{}
	h.svc.ExpiryInterval = time.Minute
	user := h.verifiedUser("uid-metrics-credit", "metrics-credit@example.test")
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	expires := h.now.Add(24 * time.Hour)
	h.source.expFacts = []domain.CreditExpiryFact{{
		LedgerEntryID: "ledger-metrics", LotID: "lot-metrics", UserID: user.ID,
		ExpiresAt: expires, Credits: 1, OccurredAt: h.now.Add(time.Second),
	}}
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		"insteadly_credit_expiry_total 1",
		`insteadly_notification_events_total{kind="credit_expired"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
}

func TestMetricsEmitOutboxPendingAndOldestAge(t *testing.T) {
	ctx := context.Background()
	sender := &scriptedSender{failAll: true}
	h := newHarness(t, sender, 0)
	registry := metrics.NewRegistry()
	h.svc.Metrics = registry
	user := h.verifiedUser("uid-metrics-pending", "metrics-pending@example.test")
	h.setPreference(user.ID, true, true, true, true)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.source.addCall(domain.CallOutcomeFact{RequestID: "request-metrics-pending", UserID: user.ID,
		CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeFailed})
	h.now = h.now.Add(2 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(30 * time.Second)
	if err := h.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_email_deliveries_total{kind="call_outcome",result="retry"} 1`,
		"insteadly_email_outbox_pending 1",
		"insteadly_email_outbox_oldest_age_seconds 30",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
}
