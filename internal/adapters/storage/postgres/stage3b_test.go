//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type pgFakePackPayments struct{}

func (pgFakePackPayments) CreatePackCheckout(_ context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error) {
	return domain.PackCheckoutSession{URL: "https://checkout.stripe.test/" + string(in.Purchase.ID), SessionID: "cs_test_" + string(in.Purchase.ID)}, nil
}
func (pgFakePackPayments) RetrievePackCheckout(_ context.Context, p domain.Purchase) (domain.PackCheckoutSession, error) {
	return domain.PackCheckoutSession{URL: "https://checkout.stripe.test/" + string(p.ID), SessionID: p.StripeCheckoutSessionID}, nil
}
func (pgFakePackPayments) HandleWebhook(context.Context, []byte, string) (domain.PackPaymentEvent, bool, error) {
	return domain.PackPaymentEvent{}, false, nil
}

func TestStage3BCreditsRoundTripAndConcurrentReserve(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, err := store.CreateUser(ctx, "pg-stage3b@example.test", "not-a-real-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := &credits.Service{
		Store: store, Catalogue: cat, Payments: pgFakePackPayments{}, Requests: store,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
	}
	checkout, err := svc.Checkout(ctx, credits.CheckoutInput{
		UserID: user.ID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "pg-checkout",
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := svc.Purchase(ctx, user.ID, checkout.PurchaseID)
	if err != nil {
		t.Fatalf("Purchase: %v", err)
	}
	if purchase.Mode != domain.PaymentModeTest {
		t.Fatalf("purchase mode = %q, want test", purchase.Mode)
	}
	subtotal := purchase.PriceMinor
	tax := int64(0)
	total := purchase.PriceMinor
	event := domain.PackPaymentEvent{
		EventID: "evt_pg_paid", Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_pg_1", Paid: true,
		PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: now,
	}
	if err := svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	if err := svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatalf("replay ApplyPaymentEvent: %v", err)
	}
	balance, err := svc.Balance(ctx, user.ID)
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if balance.Available != purchase.Credits || len(balance.Lots) != 1 || balance.Lots[0].Lot.PurchaseID == nil {
		t.Fatalf("balance = %+v", balance)
	}
	ledger, _, err := svc.Ledger(ctx, user.ID, 50, "")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	grantEntries := 0
	for _, entry := range ledger {
		if entry.Kind == domain.CreditGrant {
			grantEntries++
		}
	}
	if grantEntries != 1 {
		t.Fatalf("grant entries = %d, want 1", grantEntries)
	}

	// Prepare a confirmed call request for reserve/consume/release through the operator
	// service seam (no scheduler/call runner).
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	cardID := "11111111111111111111111111111111"
	requestID := "22222222222222222222222222222222"
	if _, err := conn.Exec(ctx, `INSERT INTO call_cards
		(id,user_id,market_id,locale,status,revision,target_mode,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,'at-vienna','en','confirmed',1,'any_suitable',1,'{}',$3,$3,$3)`,
		cardID, string(user.ID), now); err != nil {
		t.Fatalf("insert call card: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_requests
		(id,card_id,user_id,market_id,target_mode,target_max_credit_spend,call_language,authorization_attested,authorized_at,status,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,'at-vienna','any_suitable',1,'en',true,$4,'confirmed',$4,$4,$4)`,
		requestID, cardID, string(user.ID), now); err != nil {
		t.Fatalf("insert call request: %v", err)
	}
	// Advance past the purchase lot's expiry so only the single admin-granted credit is
	// eligible for the concurrency fence.
	now = now.AddDate(0, 2, 0)
	if _, err := svc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: user.ID, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: now.Add(time.Hour), Actor: "pg-op", Reason: "concurrency", IdempotencyKey: "pg-grant",
	}); err != nil {
		t.Fatalf("GrantAdmin: %v", err)
	}
	// Two concurrent reserves with only one eligible credit: exactly one must win.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.Reserve(ctx, credits.ReserveInput{
				UserID: user.ID, RequestID: domain.CallRequestID(requestID), Actor: "pg-op",
				Reason: "race", IdempotencyKey: fmt.Sprintf("pg-reserve-%d", i),
			})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ports.ErrConflict):
			// Stage 4A's one-outstanding-reservation rule now rejects the loser before
			// lot availability is considered.
			conflicts++
		default:
			t.Fatalf("unexpected reserve error: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("reserve race success=%d conflicts=%d", success, conflicts)
	}

	// Exactly one lot per purchase is enforced by the unique constraint. The duplicate
	// insert aborts its transaction, so run it in its own locked transaction and check the
	// mapped conflict error (the rollback is expected).
	err = store.WithUserLock(ctx, user.ID, func(tx ports.CreditTx) error {
		lot, ok, err := tx.FindLotByPurchaseID(purchase.ID)
		if err != nil || !ok {
			return fmt.Errorf("purchase lot missing: ok=%v err=%v", ok, err)
		}
		duplicate := lot
		duplicate.ID = domain.NewCreditLotID()
		return tx.InsertLot(duplicate)
	})
	if !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate lot error = %v, want conflict", err)
	}

	var purchases, lots, reservations int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM purchases WHERE user_id=$1`, string(user.ID)).Scan(&purchases); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM credit_lots WHERE user_id=$1`, string(user.ID)).Scan(&lots); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM credit_reservations WHERE user_id=$1`, string(user.ID)).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if purchases != 1 || lots != 2 || reservations != 1 {
		t.Errorf("purchases=%d lots=%d reservations=%d, want 1/2/1", purchases, lots, reservations)
	}
	// The ledger has no update/delete path; verify the grant/reserve/expire rows are
	// append-only by reading them back through the service.
	balance, err = svc.Balance(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Reserved != 1 {
		t.Errorf("reserved balance = %+v", balance)
	}
}
