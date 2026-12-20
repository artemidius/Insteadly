//go:build postgres

package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestStage7ENotificationCategoryPreferencesAndWithdrawalFacts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	user, err := store.CreateUser(ctx, "pg-stage7e@example.test", "not-a-real-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	pref := domain.NotificationPreference{
		UserID: user.ID, Locale: "en", CallOutcomesEmail: true, CallOutcomesInApp: true,
		CreditExpiryEmail: false, CreditExpiryInApp: true,
		CategoryPreferences: map[string]domain.NotificationCategoryPreference{
			"withdrawal_received": {Email: false, InApp: true},
		},
		UpdatedAt: now,
	}
	if err := store.SaveNotificationPreference(ctx, pref); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetNotificationPreference(ctx, user.ID)
	if err != nil || !ok || got.CategoryPreferences["withdrawal_received"].Email ||
		!got.CategoryPreferences["withdrawal_received"].InApp {
		t.Fatalf("category preferences = %+v, %v, %v", got, ok, err)
	}

	// Existing source cursors are adopted when an enablement marker is first created;
	// deploying over an existing notifications store must not reset them.
	if err := store.SetSourceWatermark(ctx, "adopted-source", now, "predeploy-cursor"); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncSourceEnablement(ctx, "enable:adopted", "adopted-source", true, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if wm, ok, err := store.GetSourceWatermark(ctx, "adopted-source"); err != nil || !ok ||
		!wm.At.Equal(now) || wm.ID != "predeploy-cursor" {
		t.Fatalf("adopted cursor = %+v, %v, %v", wm, ok, err)
	}

	// Enablement reset is atomic and re-enablement restarts at its enablement time.
	if err := store.SyncSourceEnablement(ctx, "enable:test", "test-source", true, now); err != nil {
		t.Fatal(err)
	}
	if wm, ok, err := store.GetSourceWatermark(ctx, "test-source"); err != nil || !ok || !wm.At.Equal(now) {
		t.Fatalf("enablement watermark = %+v, %v, %v", wm, ok, err)
	}
	if err := store.SetSourceWatermark(ctx, "test-source", now.Add(time.Minute), "event-1"); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncSourceEnablement(ctx, "enable:test", "test-source", false, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	reenabled := now.Add(3 * time.Minute)
	if err := store.SyncSourceEnablement(ctx, "enable:test", "test-source", true, reenabled); err != nil {
		t.Fatal(err)
	}
	if wm, ok, err := store.GetSourceWatermark(ctx, "test-source"); err != nil || !ok || !wm.At.Equal(reenabled) || wm.ID != "" {
		t.Fatalf("re-enablement watermark = %+v, %v, %v", wm, ok, err)
	}

	// The new approved confirmation kinds and subject type pass the migration checks.
	for _, kind := range []domain.NotificationKind{
		domain.NotificationWithdrawalReceived, domain.NotificationWithdrawalStatus,
		domain.NotificationWithdrawalRefunded, domain.NotificationWithdrawalRejected,
		domain.NotificationWithdrawalClosedNoRefund,
	} {
		if created, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
			ID: domain.NewNotificationEventID(), UserID: user.ID,
			Kind: kind, SubjectType: domain.NotificationSubjectWithdrawalRequest,
			SubjectID: "pg-" + string(kind), OccurredAt: now, CreatedAt: now,
			DedupeKey: string(kind) + ":pg-" + string(kind),
		}, ports.NotificationChannels{InApp: true, Email: true}); err != nil || !created {
			t.Fatalf("confirmation enqueue %s = %v, %v", kind, created, err)
		}
	}
	if err := store.RecordPendingEmailFeedback(ctx, "provider-pg-early", "bounce", now); err != nil {
		t.Fatal(err)
	}
	if pending, found, err := store.GetPendingEmailFeedback(ctx, "provider-pg-early"); err != nil || !found || pending.Kind != "bounce" {
		t.Fatalf("pending feedback = %+v, %v, %v", pending, found, err)
	}
	if pending, err := store.ListPendingEmailFeedback(ctx, "", 10); err != nil || len(pending) != 1 {
		t.Fatalf("pending feedback list = %+v, %v", pending, err)
	}
	if err := store.DeletePendingEmailFeedback(ctx, "provider-pg-early"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.GetPendingEmailFeedback(ctx, "provider-pg-early"); err != nil || found {
		t.Fatalf("pending feedback not deleted: found=%v err=%v", found, err)
	}

	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &credits.Service{
		Store: store, Catalogue: cat, Payments: pgFakePackPayments{}, Requests: store,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
		Withdrawals: &credits.WithdrawalGate{
			PolicyVersion: "policy-final-1", TermsVersion: "terms-final-1",
			WindowDays: 14, CalculationVersion: credits.WithdrawalCalculationVersion,
		},
	}
	checkout, err := svc.Checkout(ctx, credits.CheckoutInput{
		UserID: user.ID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "pg-stage7e-checkout",
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := svc.Purchase(ctx, user.ID, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, tax, total := purchase.PriceMinor, int64(0), purchase.PriceMinor
	if err := svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_pg_stage7e_paid", Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_pg_stage7e", Paid: true,
		PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: now,
	}); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	req, _, err := svc.SubmitWithdrawal(ctx, credits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: purchase.ID, IdempotencyKey: "pg-stage7e-withdrawal",
	})
	if err != nil {
		t.Fatalf("SubmitWithdrawal: %v", err)
	}
	received, err := store.ListWithdrawalReceivedFacts(ctx, now.Add(-time.Hour), "", now.Add(time.Hour), 100)
	if err != nil || len(received) != 1 || received[0].RequestID != string(req.ID) ||
		received[0].Status != domain.WithdrawalReceived {
		t.Fatalf("received facts = %+v, %v", received, err)
	}
	// A terminal status is a second safe trigger only after it is committed.
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	closed := now.Add(time.Minute)
	if _, err := conn.Exec(ctx, `UPDATE withdrawal_requests SET status='rejected', closed_at=$1, updated_at=$1 WHERE id=$2`,
		closed, string(req.ID)); err != nil {
		t.Fatal(err)
	}
	statusFacts, err := store.ListWithdrawalStatusFacts(ctx, now.Add(-time.Hour), "", now.Add(time.Hour), 100)
	if err != nil || len(statusFacts) != 1 || statusFacts[0].RequestID != string(req.ID) ||
		statusFacts[0].Status != domain.WithdrawalRejected {
		t.Fatalf("status facts = %+v, %v", statusFacts, err)
	}
}

func TestStage7EConcurrentFirstEnablementSerializes(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	marker := "enable:race-" + suffix
	source := "race-source-" + suffix

	lockConn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lockConn.Close(ctx)
	lockTx, err := lockConn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lockTx.Rollback(ctx) }()
	if _, err := lockTx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, marker); err != nil {
		t.Fatal(err)
	}
	pollConn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pollConn.Close(ctx)

	waiters := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var count int
			if err := pollConn.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count >= want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %d advisory lock waiter(s), got %d", want, count)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	first := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	second := first.Add(time.Minute)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs <- store.SyncSourceEnablement(ctx, marker, source, true, first)
	}()
	waiters(1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs <- store.SyncSourceEnablement(ctx, marker, source, true, second)
	}()
	waiters(2)
	if err := lockTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent enablement: %v", err)
		}
	}
	// The first waiter creates the marker and cursor; the second adopts both instead of
	// resetting the cursor to its later timestamp.
	wm, ok, err := store.GetSourceWatermark(ctx, source)
	if err != nil || !ok || !wm.At.Equal(first) || wm.ID != "" {
		t.Fatalf("concurrent first enablement cursor = %+v, %v, %v", wm, ok, err)
	}
	if markerRow, ok, err := store.GetSourceWatermark(ctx, marker); err != nil || !ok || markerRow.ID != "enabled" {
		t.Fatalf("concurrent enablement marker = %+v, %v, %v", markerRow, ok, err)
	}
}
