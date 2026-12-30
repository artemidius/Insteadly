package local

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/validity"
)

func localPromoPlan(t *testing.T, promo domain.PromoCode, user domain.UserID, now time.Time) ports.PromoRedemptionPlan {
	t.Helper()
	expires, err := validity.ExpiresAt(now, domain.PromoGlobalMarketTimezone, domain.PromoCreditsValidityMonths)
	if err != nil {
		t.Fatal(err)
	}
	lot, err := domain.NewPromoCreditLot(user, promo, now, expires)
	if err != nil {
		t.Fatal(err)
	}
	ledger := domain.CreditLedgerEntry{
		ID: domain.NewCreditLedgerEntryID(), UserID: user, LotID: lot.ID,
		Kind: domain.CreditGrant, Credits: promo.Points, Actor: domain.PromoGrantActor,
		Reason: domain.PromoGrantReason, IdempotencyKey: domain.PromoActivationLedgerKey(promo.ID, user),
		CreatedAt: now,
	}
	activation := domain.PromoCodeActivation{
		PromoCodeID: promo.ID, UserID: user, ActivatedAt: now, CreditLotID: lot.ID,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: domain.PromoActorKindOwner,
		ActorUserID: user, ActorRole: "user", Action: domain.PromoActionCodeActivate,
		SubjectType: domain.PromoSubjectType, SubjectID: promo.ID,
		Outcome: "allowed", ReasonCode: domain.PromoReasonCodeActivated,
	}
	return ports.PromoRedemptionPlan{Lot: lot, Ledger: ledger, Activation: activation, Audit: audit}
}

func localPromoActivationAudits(t *testing.T, store *Store) int {
	t.Helper()
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Action == domain.PromoActionCodeActivate {
			count++
		}
	}
	return count
}

func TestLocalPromoRedemptionRoundTripAndLedgerFence(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	promo := samplePromo("promo-redeem", "0123456789AB", at)
	if err := store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err != nil {
		t.Fatal(err)
	}
	user := domain.UserID("user-1")
	plan := localPromoPlan(t, promo, user, at)
	result, err := store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
		UserID: user, Code: promo.Code, Now: func() time.Time { return at },
		Build: func(now time.Time, locked domain.PromoCode) (ports.PromoRedemptionPlan, error) {
			if locked.ID != promo.ID || locked.ActivationsUsed != 1 {
				t.Fatalf("locked promo = %+v", locked)
			}
			return plan, nil
		},
	})
	if err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}
	if result.Promo.ActivationsUsed != 1 || result.Plan.Lot.ID != plan.Lot.ID {
		t.Fatalf("result = %+v", result)
	}
	lots, err := store.ListAllLots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := store.ListPromoCodes(ctx, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	promoState, err := store.loadPromoState()
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 1 || len(ledger) != 1 || len(page) != 1 || page[0].ActivationsUsed != 1 ||
		len(promoState.Activations) != 1 || localPromoActivationAudits(t, store) != 1 {
		t.Fatalf("round trip rows: lots=%d ledger=%d used=%d activations=%d",
			len(lots), len(ledger), page[0].ActivationsUsed, len(promoState.Activations))
	}
	second, err := store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
		UserID: user, Code: promo.Code, Now: func() time.Time { return at },
		Build: func(time.Time, domain.PromoCode) (ports.PromoRedemptionPlan, error) {
			t.Fatal("Build ran for an existing activation")
			return ports.PromoRedemptionPlan{}, nil
		},
	})
	if !errors.Is(err, ports.ErrPromoCodeAlreadyActivated) || second.Plan.Lot.ID != "" {
		t.Fatalf("duplicate err = %v result=%+v", err, second)
	}
	// Removing the activation row must not free the slot: the append-only ledger key is
	// the durable second fence.
	delete(promoState.Activations, promoActivationKey(promo.ID, user))
	if err := store.savePromoState(promoState); err != nil {
		t.Fatal(err)
	}
	_, err = store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
		UserID: user, Code: promo.Code, Now: func() time.Time { return at },
		Build: func(time.Time, domain.PromoCode) (ports.PromoRedemptionPlan, error) {
			t.Fatal("Build ran after activation removal")
			return ports.PromoRedemptionPlan{}, nil
		},
	})
	if !errors.Is(err, ports.ErrPromoCodeAlreadyActivated) {
		t.Fatalf("removed-activation err = %v, want already activated", err)
	}
	lots, _ = store.ListAllLots(ctx)
	ledger, _ = store.ListAllLedger(ctx)
	if len(lots) != 1 || len(ledger) != 1 || localPromoActivationAudits(t, store) != 1 {
		t.Fatalf("ledger fence granted again: lots=%d ledger=%d", len(lots), len(ledger))
	}
}

func TestLocalPromoRedemptionRollsBackInsertAndAuditFailures(t *testing.T) {
	t.Run("lot_insert_conflict", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		promo := samplePromo("promo-lot-conflict", "0123456789AB", at)
		if err := store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err != nil {
			t.Fatal(err)
		}
		user := domain.UserID("user-lot-conflict")
		plan := localPromoPlan(t, promo, user, at)
		existing := plan.Lot
		existing.ID = domain.CreditLotID("lot-conflict")
		if err := store.WithUserLock(ctx, user, func(tx ports.CreditTx) error {
			return tx.InsertLot(existing)
		}); err != nil {
			t.Fatal(err)
		}
		plan.Lot.ID = existing.ID
		plan.Activation.CreditLotID = existing.ID
		plan.Ledger.LotID = existing.ID
		_, err := store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
			UserID: user, Code: promo.Code, Now: func() time.Time { return at },
			Build: func(time.Time, domain.PromoCode) (ports.PromoRedemptionPlan, error) { return plan, nil },
		})
		if !errors.Is(err, ports.ErrPromoCodeAlreadyActivated) {
			t.Fatalf("lot conflict err = %v, want already activated", err)
		}
		assertLocalPromoRollback(t, store, promo, user, 1, 0)
	})

	t.Run("ledger_insert_conflict", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		promo := samplePromo("promo-ledger-conflict", "0123456789AC", at)
		if err := store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err != nil {
			t.Fatal(err)
		}
		user := domain.UserID("user-ledger-conflict")
		plan := localPromoPlan(t, promo, user, at)
		seedLot := plan.Lot
		seedLot.ID = domain.CreditLotID("lot-ledger-seed")
		if err := store.WithUserLock(ctx, user, func(tx ports.CreditTx) error {
			return tx.InsertLot(seedLot)
		}); err != nil {
			t.Fatal(err)
		}
		existing := plan.Ledger
		existing.ID = domain.CreditLedgerEntryID("ledger-conflict")
		existing.LotID = seedLot.ID
		existing.IdempotencyKey = "unrelated-seed-key"
		if err := store.WithUserLock(ctx, user, func(tx ports.CreditTx) error {
			return tx.InsertLedger(existing)
		}); err != nil {
			t.Fatal(err)
		}
		plan.Ledger.ID = existing.ID
		_, err := store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
			UserID: user, Code: promo.Code, Now: func() time.Time { return at },
			Build: func(time.Time, domain.PromoCode) (ports.PromoRedemptionPlan, error) { return plan, nil },
		})
		if !errors.Is(err, ports.ErrPromoCodeAlreadyActivated) {
			t.Fatalf("ledger conflict err = %v, want already activated", err)
		}
		assertLocalPromoRollback(t, store, promo, user, 1, 1)
	})

	t.Run("audit_failure", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		promo := samplePromo("promo-audit-fail", "0123456789AD", at)
		if err := store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err != nil {
			t.Fatal(err)
		}
		user := domain.UserID("user-audit-fail")
		plan := localPromoPlan(t, promo, user, at)
		if err := os.Remove(store.supportAuditPath()); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(store.supportAuditPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
			UserID: user, Code: promo.Code, Now: func() time.Time { return at },
			Build: func(time.Time, domain.PromoCode) (ports.PromoRedemptionPlan, error) { return plan, nil },
		})
		if err == nil {
			t.Fatal("redemption succeeded when the audit path is a directory")
		}
		assertLocalPromoRollback(t, store, promo, user, 0, 0)
	})
}

func assertLocalPromoRollback(t *testing.T, store *Store, promo domain.PromoCode, user domain.UserID, wantLots, wantLedger int) {
	t.Helper()
	creditState, err := store.loadCreditState()
	if err != nil {
		t.Fatal(err)
	}
	promoState, err := store.loadPromoState()
	if err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, candidate := range promoState.PromoCodes {
		if candidate.ID == promo.ID {
			used = candidate.ActivationsUsed
		}
	}
	if len(creditState.Lots) != wantLots {
		t.Fatalf("rolled-back credit lots = %d, want %d", len(creditState.Lots), wantLots)
	}
	if len(creditState.Ledger) != wantLedger {
		t.Fatalf("rolled-back credit ledger = %d, want %d", len(creditState.Ledger), wantLedger)
	}
	if used != 0 || len(promoState.Activations) != 0 {
		t.Fatalf("rolled-back promo state: used=%d activations=%d", used, len(promoState.Activations))
	}
	if _, ok := promoState.Activations[promoActivationKey(promo.ID, user)]; ok {
		t.Fatal("rolled-back activation row remains")
	}
}
