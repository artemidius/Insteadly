package local

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func samplePromo(id, code string, at time.Time) domain.PromoCode {
	return domain.PromoCode{
		ID: id, Code: code, Points: 100, ActivateBefore: at.Add(24 * time.Hour),
		ActivationLimit: 1, ActivationsUsed: 0, CreatedBy: domain.UserID("actor"), CreatedAt: at,
	}
}

func samplePromoAudit(promoID string) domain.OperatorAuditEvent {
	return domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: time.Now().UTC(),
		ActorKind: "admin", ActorRole: "admin", ActorUserID: domain.UserID("actor"),
		Action: domain.PromoActionCodeCreate, SubjectType: domain.PromoSubjectType,
		SubjectID: promoID, Outcome: "allowed", ReasonCode: domain.PromoReasonCodeCreated,
	}
}

func promoAuditsLocal(t *testing.T, store *Store) []domain.OperatorAuditEvent {
	t.Helper()
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatal(err)
	}
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range events {
		if event.Action == domain.PromoActionCodeCreate {
			out = append(out, event)
		}
	}
	return out
}

func TestLocalPromoRoundTripAndStablePaging(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	first := samplePromo("promo-1", "0123456789AB", base)
	second := samplePromo("promo-2", "0123456789AC", base.Add(time.Minute))
	third := samplePromo("promo-3", "0123456789AD", base.Add(2*time.Minute))
	for _, promo := range []domain.PromoCode{first, second, third} {
		if err := store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err != nil {
			t.Fatalf("CreatePromoCode %s: %v", promo.ID, err)
		}
	}
	page, next, err := store.ListPromoCodes(ctx, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || next == "" || page[0].ID != third.ID || page[1].ID != second.ID {
		t.Fatalf("first page = %+v next=%q", page, next)
	}
	got := page[0]
	if got.Code != third.Code || got.Points != third.Points ||
		!got.ActivateBefore.Equal(third.ActivateBefore) || got.ActivationLimit != third.ActivationLimit ||
		got.ActivationsUsed != 0 || got.CreatedBy != third.CreatedBy || !got.CreatedAt.Equal(third.CreatedAt) {
		t.Fatalf("round trip = %+v, want %+v", got, third)
	}
	rest, next2, err := store.ListPromoCodes(ctx, 2, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || next2 != "" || rest[0].ID != first.ID {
		t.Fatalf("second page = %+v next=%q", rest, next2)
	}
	if _, _, err := store.ListPromoCodes(ctx, 2, "not-a-cursor"); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("invalid cursor err = %v", err)
	}
	if audits := promoAuditsLocal(t, store); len(audits) != 3 {
		t.Fatalf("promo audits = %d, want 3", len(audits))
	}
}

func TestLocalPromoDuplicateWritesNeitherRowAndAuditFailureRollsBack(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	first := samplePromo("promo-first", "0123456789AB", at)
	if err := store.CreatePromoCode(ctx, first, samplePromoAudit(first.ID)); err != nil {
		t.Fatal(err)
	}
	duplicate := samplePromo("promo-duplicate", first.Code, at.Add(time.Minute))
	if err := store.CreatePromoCode(ctx, duplicate, samplePromoAudit(duplicate.ID)); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate err = %v, want conflict", err)
	}
	page, _, err := store.ListPromoCodes(ctx, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].ID != first.ID || len(promoAuditsLocal(t, store)) != 1 {
		t.Fatalf("duplicate wrote rows: promos=%d audits=%d", len(page), len(promoAuditsLocal(t, store)))
	}

	// A failed audit append must remove the just-written promo and leave no audit row.
	broken := newStore(t)
	if err := os.MkdirAll(broken.supportAuditPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	promo := samplePromo("promo-audit-fail", "0123456789AE", at)
	if err := broken.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID)); err == nil {
		t.Fatal("create succeeded when the audit path was a directory")
	}
	page, _, err = broken.ListPromoCodes(ctx, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 0 {
		t.Fatalf("audit failure left promo rows: %+v", page)
	}
}

func TestLocalPromoConcurrentDuplicateCreatesOneAtomicRow(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, id := range []string{"promo-race-a", "promo-race-b"} {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			promo := samplePromo(id, "0123456789AF", at)
			errs[i] = store.CreatePromoCode(ctx, promo, samplePromoAudit(promo.ID))
		}(i, id)
	}
	wg.Wait()
	success, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ports.ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d errs=%v", success, conflicts, errs)
	}
	page, _, err := store.ListPromoCodes(ctx, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || len(promoAuditsLocal(t, store)) != 1 {
		t.Fatalf("race wrote rows: promos=%d audits=%d", len(page), len(promoAuditsLocal(t, store)))
	}
}
