package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func promoAudits(t *testing.T, store *local.Store) []domain.OperatorAuditEvent {
	t.Helper()
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatalf("ListOperatorAudit: %v", err)
	}
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range events {
		if event.Action == domain.PromoActionCodeCreate {
			out = append(out, event)
		}
	}
	return out
}

func TestPromoCodeCreateDefaultsDateAndAudit(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	actor := addUser(t, store, "uid-promo-admin", "promo-admin@example.test", adminTestNow)
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", actor.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	created, err := service.CreatePromoCode(ctx, actor.ID, CreatePromoInput{
		Points:         250,
		ActivateBefore: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("CreatePromoCode: %v", err)
	}
	if created.ID == "" || len(created.Code) != domain.PromoCodeLength {
		t.Fatalf("created = %+v", created)
	}
	if created.Points != 250 || created.ActivationLimit != 1 || created.ActivationsUsed != 0 {
		t.Fatalf("created values = %+v", created)
	}
	if created.CreatedBy != actor.ID || !created.CreatedAt.Equal(adminTestNow) {
		t.Fatalf("creator/time = %+v", created)
	}
	if want := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC); !created.ActivateBefore.Equal(want) {
		t.Fatalf("activate_before = %v, want %v", created.ActivateBefore, want)
	}
	page, next, err := service.ListPromoCodes(ctx, actor.ID, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if next != "" || len(page) != 1 || page[0].ID != created.ID {
		t.Fatalf("list = %+v next=%q", page, next)
	}
	audits := promoAudits(t, store)
	if len(audits) != 1 {
		t.Fatalf("promo audit rows = %d, want 1", len(audits))
	}
	audit := audits[0]
	if audit.ActorKind != "admin" || audit.ActorRole != "admin" || audit.ActorUserID != actor.ID ||
		audit.SubjectType != "promo_code" || audit.SubjectID != created.ID ||
		audit.Outcome != "allowed" || audit.ReasonCode != "promo_code_created" || len(audit.Metadata) != 0 {
		t.Fatalf("audit = %+v", audit)
	}
	lots, err := store.ListAllLots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 0 || len(ledger) != 0 {
		t.Fatalf("promo creation wrote credits: lots=%d ledger=%d", len(lots), len(ledger))
	}
}

func TestPromoCodeCreateValidatesAdminDateLimitAndRange(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	actor := addUser(t, store, "uid-promo-actor", "promo-actor@example.test", adminTestNow)
	plain := addUser(t, store, "uid-promo-plain", "promo-plain@example.test", adminTestNow)
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", actor.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	zero, negative, tooLarge := 0, -1, 2147483648
	valid := CreatePromoInput{Points: 1, ActivateBefore: "2026-12-31"}
	invalid := []CreatePromoInput{
		{Points: 0, ActivateBefore: "2026-12-31"},
		{Points: -1, ActivateBefore: "2026-12-31"},
		{Points: 2147483648, ActivateBefore: "2026-12-31"},
		{Points: 10, ActivateBefore: "2026-12-30"},
		{Points: 10, ActivateBefore: "2026-13-01"},
		{Points: 10, ActivateBefore: "2026-12-31T00:00:00Z"},
		{Points: 10, ActivateBefore: ""},
		{Points: 10, ActivateBefore: "2026-12-31", ActivationLimit: &zero},
		{Points: 10, ActivateBefore: "2026-12-31", ActivationLimit: &negative},
		{Points: 10, ActivateBefore: "2026-12-31", ActivationLimit: &tooLarge},
	}
	for _, input := range invalid {
		if _, err := service.CreatePromoCode(ctx, actor.ID, input); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("CreatePromoCode(%+v) err = %v, want invalid input", input, err)
		}
	}
	if _, err := service.CreatePromoCode(ctx, plain.ID, valid); !errors.Is(err, ports.ErrAdminForbidden) {
		t.Fatalf("non-admin err = %v", err)
	}
	if _, _, err := service.ListPromoCodes(ctx, plain.ID, 25, ""); !errors.Is(err, ports.ErrAdminForbidden) {
		t.Fatalf("non-admin list err = %v", err)
	}
	// A fixed clock exactly at the date-only deadline proves the exclusive boundary at
	// creation, not just inside the domain predicate.
	service.Now = func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) }
	if _, err := service.CreatePromoCode(ctx, actor.ID, valid); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("equal deadline err = %v, want invalid input", err)
	}
	service.Now = func() time.Time { return adminTestNow }
	page, _, err := service.ListPromoCodes(ctx, actor.ID, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 0 || len(promoAudits(t, store)) != 0 {
		t.Fatalf("invalid creates left rows: promos=%d audits=%d", len(page), len(promoAudits(t, store)))
	}
}

func TestPromoCodeCreateSupportsExplicitLimit(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	actor := addUser(t, store, "uid-promo-limit", "promo-limit@example.test", adminTestNow)
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", actor.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	limit := 5
	created, err := service.CreatePromoCode(ctx, actor.ID, CreatePromoInput{
		Points: 10, ActivateBefore: "2026-12-31", ActivationLimit: &limit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ActivationLimit != 5 || created.ActivationsUsed != 0 {
		t.Fatalf("created = %+v", created)
	}
}

type promoRetryStore struct {
	ports.AdminStore
	remaining int
	attempts  int
}

func (s *promoRetryStore) CreatePromoCode(ctx context.Context, promo domain.PromoCode, audit domain.OperatorAuditEvent) error {
	s.attempts++
	if s.remaining > 0 {
		s.remaining--
		return ports.ErrConflict
	}
	return s.AdminStore.CreatePromoCode(ctx, promo, audit)
}

func TestPromoCodeCollisionRetriesWholeAttemptAndExhaustionFails(t *testing.T) {
	_, store := newAdminTest(t)
	ctx := context.Background()
	actor := addUser(t, store, "uid-promo-retry", "promo-retry@example.test", adminTestNow)
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", actor.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	wrapped := &promoRetryStore{AdminStore: store, remaining: 2}
	service := &Service{Store: wrapped, Users: store, Now: func() time.Time { return adminTestNow }}
	created, err := service.CreatePromoCode(ctx, actor.ID, CreatePromoInput{Points: 10, ActivateBefore: "2026-12-31"})
	if err != nil {
		t.Fatalf("retry create: %v", err)
	}
	if wrapped.attempts != 3 {
		t.Fatalf("attempts = %d, want 3", wrapped.attempts)
	}
	page, _, err := service.ListPromoCodes(ctx, actor.ID, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].ID != created.ID || len(promoAudits(t, store)) != 1 {
		t.Fatalf("rows/audits after retry = %d/%d", len(page), len(promoAudits(t, store)))
	}

	exhaustedStore := &promoRetryStore{AdminStore: store, remaining: promoGenerationAttempts}
	exhausted := &Service{Store: exhaustedStore, Users: store, Now: func() time.Time { return adminTestNow }}
	if _, err := exhausted.CreatePromoCode(ctx, actor.ID, CreatePromoInput{Points: 10, ActivateBefore: "2026-12-31"}); err == nil {
		t.Fatal("exhausted code generation succeeded")
	} else if errors.Is(err, ports.ErrConflict) {
		t.Fatalf("exhaustion surfaced as a client-visible conflict: %v", err)
	}
	if exhaustedStore.attempts != promoGenerationAttempts {
		t.Fatalf("exhaustion attempts = %d, want %d", exhaustedStore.attempts, promoGenerationAttempts)
	}
	page, _, err = exhausted.ListPromoCodes(ctx, actor.ID, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || len(promoAudits(t, store)) != 1 {
		t.Fatalf("exhaustion wrote rows: promos=%d audits=%d", len(page), len(promoAudits(t, store)))
	}
}

func TestPromoCodeListOrdersPagesAndKeepsUsedZero(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	actor := addUser(t, store, "uid-promo-page", "promo-page@example.test", adminTestNow)
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", actor.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	clock := adminTestNow
	service.Now = func() time.Time { return clock }
	var ids []string
	for i := 0; i < 3; i++ {
		created, err := service.CreatePromoCode(ctx, actor.ID, CreatePromoInput{
			Points: 10 + i, ActivateBefore: "2026-12-31",
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
		clock = clock.Add(time.Minute)
	}
	first, next, err := service.ListPromoCodes(ctx, actor.ID, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || next == "" {
		t.Fatalf("first page = %d next=%q", len(first), next)
	}
	if first[0].ID != ids[2] || first[1].ID != ids[1] {
		t.Fatalf("first page order = %v, want newest-first", []string{first[0].ID, first[1].ID})
	}
	second, next2, err := service.ListPromoCodes(ctx, actor.ID, 2, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || next2 != "" || second[0].ID != ids[0] {
		t.Fatalf("second page = %+v next=%q", second, next2)
	}
	for _, promo := range append(first, second...) {
		if promo.ActivationsUsed != 0 {
			t.Errorf("listed activations_used = %d, want 0", promo.ActivationsUsed)
		}
	}
	if len(promoAudits(t, store)) != 3 {
		t.Fatalf("promo audits = %d, want 3", len(promoAudits(t, store)))
	}
}
