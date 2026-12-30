package credits

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func (f *fixture) createPromoForTest(t *testing.T, code string, points, limit int, deadline time.Time) domain.PromoCode {
	t.Helper()
	promo := domain.PromoCode{
		ID: domain.NewPromoCodeID(), Code: code, Points: points,
		ActivateBefore: deadline, ActivationLimit: limit, ActivationsUsed: 0,
		CreatedBy: domain.UserID("promo-admin"), CreatedAt: *f.now,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: *f.now, ActorKind: "admin",
		ActorUserID: promo.CreatedBy, ActorRole: "admin", Action: domain.PromoActionCodeCreate,
		SubjectType: domain.PromoSubjectType, SubjectID: promo.ID,
		Outcome: "allowed", ReasonCode: domain.PromoReasonCodeCreated,
	}
	if err := f.store.CreatePromoCode(context.Background(), promo, audit); err != nil {
		t.Fatalf("CreatePromoCode: %v", err)
	}
	return promo
}

func promoActivationAudits(t *testing.T, f *fixture) []domain.OperatorAuditEvent {
	t.Helper()
	events, _, err := f.store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatalf("ListOperatorAudit: %v", err)
	}
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range events {
		if event.Action == domain.PromoActionCodeActivate {
			out = append(out, event)
		}
	}
	return out
}

func promoUsed(t *testing.T, f *fixture) int {
	t.Helper()
	page, _, err := f.store.ListPromoCodes(context.Background(), 10, "")
	if err != nil {
		t.Fatalf("ListPromoCodes: %v", err)
	}
	if len(page) == 0 {
		return 0
	}
	return page[0].ActivationsUsed
}

func TestRedeemPromoCreatesOneGlobalLotGrantAndAudit(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	code := "0123456789AB"
	promo := f.createPromoForTest(t, code, 25, 1, f.now.Add(time.Hour))

	result, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{
		UserID: f.user, ActorRole: domain.UserRoleUser, Code: "  0123-4567-89ab  ",
	})
	if err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}
	wantExpiry := time.Date(2027, 12, 20, 0, 0, 0, 0, time.UTC)
	if result.CreditsGranted != 25 || !result.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("result = %+v, want 25 credits expiring %s", result, wantExpiry)
	}
	lots, err := f.store.ListAllLots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 1 {
		t.Fatalf("lots = %d, want 1", len(lots))
	}
	lot := lots[0]
	if lot.Source != domain.CreditLotPromo || lot.PurchaseID != nil || lot.UserID != f.user ||
		lot.MarketID != domain.PromoGlobalMarketID || lot.MarketTimezone != domain.PromoGlobalMarketTimezone ||
		lot.CreditsGranted != 25 || !lot.ExpiresAt.Equal(wantExpiry) ||
		lot.GrantedBy != domain.PromoGrantActor || lot.GrantReason != domain.PromoGrantReason {
		t.Fatalf("promo lot = %+v", lot)
	}
	ledger, err := f.store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 1 {
		t.Fatalf("ledger = %d, want 1", len(ledger))
	}
	entry := ledger[0]
	if entry.Kind != domain.CreditGrant || entry.Credits != 25 || entry.LotID != lot.ID ||
		entry.Actor != domain.PromoGrantActor || entry.Reason != domain.PromoGrantReason ||
		entry.IdempotencyKey != domain.PromoActivationLedgerKey(promo.ID, f.user) {
		t.Fatalf("grant entry = %+v", entry)
	}
	audits := promoActivationAudits(t, f)
	if len(audits) != 1 {
		t.Fatalf("activation audits = %d, want 1", len(audits))
	}
	audit := audits[0]
	if audit.ActorKind != domain.PromoActorKindOwner || audit.ActorUserID != f.user || audit.ActorRole != "user" ||
		audit.SubjectType != domain.PromoSubjectType || audit.SubjectID != promo.ID ||
		audit.Outcome != "allowed" || audit.ReasonCode != domain.PromoReasonCodeActivated || len(audit.Metadata) != 0 {
		t.Fatalf("activation audit = %+v", audit)
	}
	if used := promoUsed(t, f); used != 1 {
		t.Fatalf("activations_used = %d, want 1", used)
	}
	balance := balanceFor(t, f.svc, f.user)
	if balance.Available != 25 || len(balance.Lots) != 1 || balance.Lots[0].Lot.ID != lot.ID {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestRedeemPromoRejectsInvalidCodeWithoutRowsOrEcho(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	f.createPromoForTest(t, "0123456789AB", 10, 1, f.now.Add(time.Hour))
	for _, code := range []string{"", "0123456789A", "0123456789ABC", "0123456789AI", strings.Repeat("A", 65)} {
		_, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: code})
		if !errors.Is(err, ports.ErrPromoCodeInvalid) {
			t.Fatalf("RedeemPromo(%q) err = %v, want invalid", code, err)
		}
		if code != "" && strings.Contains(err.Error(), code) {
			t.Fatalf("invalid-code error echoed the submitted value: %v", err)
		}
	}
	lots, _ := f.store.ListAllLots(ctx)
	ledger, _ := f.store.ListAllLedger(ctx)
	if len(lots) != 0 || len(ledger) != 0 || len(promoActivationAudits(t, f)) != 0 || promoUsed(t, f) != 0 {
		t.Fatalf("invalid codes left rows: lots=%d ledger=%d", len(lots), len(ledger))
	}
}

func TestRedeemPromoDeadlineIsExclusiveUTCAtClaimTime(t *testing.T) {
	original := time.Local
	time.Local = time.FixedZone("synthetic-local", 9*60*60)
	t.Cleanup(func() { time.Local = original })
	deadline := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		now     time.Time
		wantErr error
	}{
		{"one_nanosecond_before", deadline.Add(-time.Nanosecond), nil},
		{"equal", deadline, ports.ErrPromoCodeExpired},
		{"after", deadline.Add(time.Nanosecond), ports.ErrPromoCodeExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "at-vienna")
			ctx := context.Background()
			f.createPromoForTest(t, "0123456789AB", 7, 1, deadline)
			*f.now = tc.now
			_, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB"})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			lots, _ := f.store.ListAllLots(ctx)
			ledger, _ := f.store.ListAllLedger(ctx)
			used := promoUsed(t, f)
			if tc.wantErr != nil {
				if len(lots) != 0 || len(ledger) != 0 || used != 0 || len(promoActivationAudits(t, f)) != 0 {
					t.Fatalf("expired redemption left rows: lots=%d ledger=%d used=%d", len(lots), len(ledger), used)
				}
			} else if len(lots) != 1 || len(ledger) != 1 || used != 1 {
				t.Fatalf("open redemption rows: lots=%d ledger=%d used=%d", len(lots), len(ledger), used)
			}
		})
	}
}

func TestRedeemPromoGrantExpiryIsTwelveMonthsExclusiveUTC(t *testing.T) {
	original := time.Local
	time.Local = time.FixedZone("synthetic-local", -7*60*60)
	t.Cleanup(func() { time.Local = original })
	cases := []struct {
		name       string
		activation time.Time
		wantExpiry time.Time
	}{
		{"month_end", time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC), time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)},
		{"leap_day_clamps", time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC), time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"year_end", time.Date(2027, 12, 31, 12, 0, 0, 0, time.UTC), time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "at-vienna")
			ctx := context.Background()
			*f.now = tc.activation
			promo := f.createPromoForTest(t, "0123456789AB", 3, 1, tc.activation.Add(48*time.Hour))
			result, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB"})
			if err != nil {
				t.Fatalf("RedeemPromo: %v", err)
			}
			if !result.ExpiresAt.Equal(tc.wantExpiry) {
				t.Fatalf("expiry = %s, want %s", result.ExpiresAt, tc.wantExpiry)
			}
			if result.ExpiresAt.Equal(promo.ActivateBefore) {
				t.Fatal("credit expiry reused the activation deadline")
			}
		})
	}
}

func TestRedeemPromoAlreadyActivatedAndExhaustedNeverGrantAgain(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	promo := f.createPromoForTest(t, "0123456789AB", 10, 1, f.now.Add(time.Hour))
	if _, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB"}); !errors.Is(err, ports.ErrPromoCodeAlreadyActivated) {
		t.Fatalf("same-user repeat err = %v, want already activated", err)
	}
	if _, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.other, ActorRole: domain.UserRoleUser, Code: "0123456789AB"}); !errors.Is(err, ports.ErrPromoCodeExhausted) {
		t.Fatalf("last-slot repeat err = %v, want exhausted", err)
	}
	lots, _ := f.store.ListAllLots(ctx)
	ledger, _ := f.store.ListAllLedger(ctx)
	if len(lots) != 1 || len(ledger) != 1 || promoUsed(t, f) != 1 || len(promoActivationAudits(t, f)) != 1 {
		t.Fatalf("repeat granted again: lots=%d ledger=%d used=%d", len(lots), len(ledger), promoUsed(t, f))
	}
	if lots[0].CreditsGranted != promo.Points || ledger[0].Credits != promo.Points {
		t.Fatal("granted points changed across repeats")
	}
}

func TestRedeemPromoConcurrentSameUserAndLastSlot(t *testing.T) {
	t.Run("same_user", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		ctx := context.Background()
		f.createPromoForTest(t, "0123456789AB", 9, 5, f.now.Add(time.Hour))
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = f.svc.RedeemPromo(ctx, RedeemPromoInput{
					UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB",
				})
			}(i)
		}
		wg.Wait()
		success, already := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				success++
			case errors.Is(err, ports.ErrPromoCodeAlreadyActivated):
				already++
			default:
				t.Fatalf("unexpected concurrent error: %v", err)
			}
		}
		if success != 1 || already != 1 {
			t.Fatalf("success=%d already=%d, want 1/1", success, already)
		}
		lots, _ := f.store.ListAllLots(ctx)
		ledger, _ := f.store.ListAllLedger(ctx)
		if len(lots) != 1 || len(ledger) != 1 || promoUsed(t, f) != 1 || len(promoActivationAudits(t, f)) != 1 {
			t.Fatalf("same-user race granted again: lots=%d ledger=%d used=%d", len(lots), len(ledger), promoUsed(t, f))
		}
	})

	t.Run("last_slot", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		ctx := context.Background()
		f.createPromoForTest(t, "0123456789AB", 4, 1, f.now.Add(time.Hour))
		users := []domain.UserID{f.user, f.other}
		errs := make([]error, len(users))
		var wg sync.WaitGroup
		for i := range users {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = f.svc.RedeemPromo(ctx, RedeemPromoInput{
					UserID: users[i], ActorRole: domain.UserRoleUser, Code: "0123456789AB",
				})
			}(i)
		}
		wg.Wait()
		success, exhausted := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				success++
			case errors.Is(err, ports.ErrPromoCodeExhausted):
				exhausted++
			default:
				t.Fatalf("unexpected last-slot error: %v", err)
			}
		}
		if success != 1 || exhausted != 1 {
			t.Fatalf("success=%d exhausted=%d, want 1/1", success, exhausted)
		}
		lots, _ := f.store.ListAllLots(ctx)
		ledger, _ := f.store.ListAllLedger(ctx)
		if len(lots) != 1 || len(ledger) != 1 || promoUsed(t, f) != 1 || len(promoActivationAudits(t, f)) != 1 {
			t.Fatalf("last-slot race over-consumed: lots=%d ledger=%d used=%d", len(lots), len(ledger), promoUsed(t, f))
		}
	})
}

func TestPromoCreditLotIsGlobalForReserveWhileAdminLotsStayScoped(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	f.createPromoForTest(t, "0123456789AB", 2, 1, f.now.Add(time.Hour))
	if _, err := f.svc.RedeemPromo(ctx, RedeemPromoInput{UserID: f.user, ActorRole: domain.UserRoleUser, Code: "0123456789AB"}); err != nil {
		t.Fatal(err)
	}
	lot, err := f.svc.GrantAdmin(ctx, AdminGrantInput{
		UserID: f.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: f.now.Add(time.Hour), Actor: "op", Reason: "scoped", IdempotencyKey: "scoped",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := f.addRequest("request-other-market", "de-berlin")
	reservation, err := f.svc.Reserve(ctx, ReserveInput{
		UserID: f.user, RequestID: request, Actor: "test", Reason: "global promo", IdempotencyKey: "reserve-promo",
	})
	if err != nil {
		t.Fatalf("global promo reserve: %v", err)
	}
	if reservation.LotID == lot.ID {
		t.Fatal("cross-market reserve used the admin lot")
	}
	balance := balanceFor(t, f.svc, f.user)
	if len(balance.Lots) != 2 {
		t.Fatalf("lots = %d, want 2", len(balance.Lots))
	}
	for _, lotBalance := range balance.Lots {
		if lotBalance.Lot.ID == reservation.LotID && lotBalance.Lot.Source != domain.CreditLotPromo {
			t.Fatalf("global reserve picked source %q", lotBalance.Lot.Source)
		}
	}
}

func TestPromoGlobalSentinelIsRejectedByScopedCreationPaths(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{
		UserID: f.user, Credits: 1, MarketID: domain.PromoGlobalMarketID, MarketTimezone: domain.PromoGlobalMarketTimezone,
		ExpiresAt: f.now.Add(time.Hour), Actor: "op", Reason: "bad", IdempotencyKey: "bad-global",
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("global admin grant err = %v, want invalid", err)
	}
	if _, err := f.svc.Checkout(ctx, CheckoutInput{
		UserID: f.user, OfferID: "calls-5", MarketID: domain.PromoGlobalMarketID, IdempotencyKey: "global-checkout",
	}); !errors.Is(err, ports.ErrNotPurchasable) {
		t.Fatalf("global checkout err = %v, want not purchasable", err)
	}
	// A stored purchase with the sentinel must not create a market-scoped promo-like lot.
	purchase := domain.Purchase{
		ID: domain.NewPurchaseID(), UserID: f.user, OfferID: "calls-5", OfferVersion: "v1",
		MarketID: domain.PromoGlobalMarketID, MarketTimezone: domain.PromoGlobalMarketTimezone,
		Mode: domain.PaymentModeTest, Credits: 5, ValidityMonths: 1, PriceMinor: 100, Currency: "EUR",
		TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: "price_x",
		Status: domain.PurchaseCheckoutPending, IdempotencyKey: "purchase-global",
		CreatedAt: *f.now, UpdatedAt: *f.now,
	}
	if err := f.store.WithUserLock(ctx, f.user, func(tx ports.CreditTx) error {
		return tx.InsertPurchase(purchase)
	}); err != nil {
		t.Fatal(err)
	}
	event := domain.PackPaymentEvent{
		EventID: "evt-global", Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		Paid: true, PaymentStatus: "paid", AmountSubtotalMinor: int64Ptr(100),
		AmountTaxMinor: int64Ptr(0), AmountTotalMinor: int64Ptr(100), Currency: "EUR",
		OccurredAt: *f.now,
	}
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	stored, err := f.store.GetPurchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.PurchaseNeedsReview {
		t.Fatalf("sentinel purchase status = %q, want needs_review", stored.Status)
	}
	lots, _ := f.store.ListAllLots(ctx)
	if len(lots) != 0 {
		t.Fatalf("sentinel purchase created %d lots", len(lots))
	}
}

func int64Ptr(v int64) *int64 { return &v }
