//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func createPromoPGAt(t *testing.T, store interface {
	CreatePromoCode(context.Context, domain.PromoCode, domain.OperatorAuditEvent) error
}, actor domain.UserID, code string, points, limit int, deadline time.Time) domain.PromoCode {
	t.Helper()
	now := deadline.Add(-24 * time.Hour)
	promo := domain.PromoCode{
		ID: domain.NewPromoCodeID(), Code: code, Points: points,
		ActivateBefore: deadline, ActivationLimit: limit, ActivationsUsed: 0,
		CreatedBy: actor, CreatedAt: now,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: "admin",
		ActorUserID: actor, ActorRole: "admin", Action: domain.PromoActionCodeCreate,
		SubjectType: domain.PromoSubjectType, SubjectID: promo.ID,
		Outcome: "allowed", ReasonCode: domain.PromoReasonCodeCreated,
	}
	if err := store.CreatePromoCode(context.Background(), promo, audit); err != nil {
		t.Fatalf("CreatePromoCode %s: %v", code, err)
	}
	return promo
}

func pgCount(t *testing.T, conn *pgx.Conn, query string, args ...any) int {
	t.Helper()
	var count int
	if err := conn.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	return count
}

func installPromoFailureTrigger(t *testing.T, conn *pgx.Conn, table, tag string) func() {
	t.Helper()
	fn := "synthetic_promo_fail_" + tag
	trig := "synthetic_promo_fail_" + tag + "_trig"
	if _, err := conn.Exec(context.Background(), fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $fn$
		BEGIN RAISE EXCEPTION 'synthetic promo failure'; END
		$fn$;
		DROP TRIGGER IF EXISTS %s ON %s;
		CREATE TRIGGER %s BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION %s();`,
		fn, trig, table, trig, table, fn)); err != nil {
		t.Fatalf("install failure trigger on %s: %v", table, err)
	}
	return func() {
		_, _ = conn.Exec(context.Background(), fmt.Sprintf(
			"DROP TRIGGER IF EXISTS %s ON %s; DROP FUNCTION IF EXISTS %s();", trig, table, fn))
	}
}

func insertPromoRequest(t *testing.T, conn *pgx.Conn, userID domain.UserID, market string, now time.Time) domain.CallRequestID {
	t.Helper()
	cardID := domain.NewCallCardID()
	requestID := domain.NewCallRequestID()
	if _, err := conn.Exec(context.Background(), `INSERT INTO call_cards
		(id,user_id,market_id,locale,status,revision,target_mode,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,'en','confirmed',1,'any_suitable',1,'{}',$4,$4,$4)`,
		string(cardID), string(userID), market, now); err != nil {
		t.Fatalf("insert call card: %v", err)
	}
	if _, err := conn.Exec(context.Background(), `INSERT INTO call_requests
		(id,card_id,user_id,market_id,target_mode,target_max_credit_spend,call_language,authorization_attested,authorized_at,status,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,$4,'any_suitable',1,'en',true,$5,'confirmed',$5,$5,$5)`,
		string(requestID), string(cardID), string(userID), market, now); err != nil {
		t.Fatalf("insert call request: %v", err)
	}
	return requestID
}

func TestPostgresPromoRedemptionRowsAndGlobalEligibility(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner := newPromoPGUser(t, store, suffix, "owner")
	user := newPromoPGUser(t, store, suffix, "redeemer")
	scoped := newPromoPGUser(t, store, suffix, "scoped")
	fixed := time.Date(2030, 2, 28, 10, 0, 0, 0, time.UTC)
	promo := createPromoPGAt(t, store, owner.ID, "0123456789AB", 5, 1, fixed.Add(time.Hour))
	svc := &credits.Service{Store: store, Requests: store, Now: func() time.Time { return fixed }}

	result, err := svc.RedeemPromo(ctx, credits.RedeemPromoInput{
		UserID: user.ID, ActorRole: domain.UserRoleUser, Code: " 0123-4567-89ab ",
	})
	if err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}
	wantExpiry := time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC)
	if result.CreditsGranted != 5 || !result.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("result = %+v, want expiry %s", result, wantExpiry)
	}
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	key := domain.PromoActivationLedgerKey(promo.ID, user.ID)
	if got := pgCount(t, conn, `SELECT count(*) FROM credit_lots WHERE user_id=$1 AND source='promo' AND market_id=$2 AND market_timezone=$3 AND purchase_id IS NULL AND credits_granted=5 AND expires_at=$4`,
		string(user.ID), domain.PromoGlobalMarketID, domain.PromoGlobalMarketTimezone, wantExpiry); got != 1 {
		t.Fatalf("promo lots = %d, want 1", got)
	}
	if got := pgCount(t, conn, `SELECT count(*) FROM credit_ledger_entries WHERE user_id=$1 AND kind='grant' AND idempotency_key=$2 AND credits=5 AND actor=$3 AND reason=$4`,
		string(user.ID), key, domain.PromoGrantActor, domain.PromoGrantReason); got != 1 {
		t.Fatalf("promo ledger entries = %d, want 1", got)
	}
	if got := pgCount(t, conn, `SELECT count(*) FROM promo_code_activations WHERE promo_code_id=$1 AND user_id=$2`, promo.ID, string(user.ID)); got != 1 {
		t.Fatalf("activation rows = %d, want 1", got)
	}
	if got := pgCount(t, conn, `SELECT count(*) FROM operator_audit_events WHERE action=$1 AND subject_id=$2 AND actor_kind=$3 AND actor_user_id=$4 AND outcome='allowed' AND reason_code=$5`,
		domain.PromoActionCodeActivate, promo.ID, domain.PromoActorKindOwner, string(user.ID), domain.PromoReasonCodeActivated); got != 1 {
		t.Fatalf("activation audit rows = %d, want 1", got)
	}
	if got := pgCount(t, conn, `SELECT activations_used FROM promo_codes WHERE id=$1`, promo.ID); got != 1 {
		t.Fatalf("activations_used = %d, want 1", got)
	}

	request := insertPromoRequest(t, conn, user.ID, "de-berlin", fixed)
	reservation, err := svc.Reserve(ctx, credits.ReserveInput{
		UserID: user.ID, RequestID: request, Actor: "pg-op", Reason: "global promo", IdempotencyKey: "pg-promo-reserve",
	})
	if err != nil {
		t.Fatalf("global promo Reserve: %v", err)
	}
	var reservedSource string
	if err := conn.QueryRow(ctx, `SELECT source FROM credit_lots WHERE id=$1`, string(reservation.LotID)).Scan(&reservedSource); err != nil {
		t.Fatal(err)
	}
	if reservedSource != string(domain.CreditLotPromo) {
		t.Fatalf("cross-market reserve used source %q", reservedSource)
	}
	// A market-scoped admin lot still cannot cross into another market.
	if _, err := svc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: scoped.ID, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: fixed.Add(time.Hour), Actor: "pg-op", Reason: "scoped", IdempotencyKey: "pg-scoped",
	}); err != nil {
		t.Fatalf("GrantAdmin: %v", err)
	}
	otherMarket := insertPromoRequest(t, conn, scoped.ID, "de-berlin", fixed)
	if _, err := svc.Reserve(ctx, credits.ReserveInput{
		UserID: scoped.ID, RequestID: otherMarket, Actor: "pg-op", Reason: "scoped", IdempotencyKey: "pg-scoped-reserve",
	}); !errors.Is(err, ports.ErrInsufficientCredits) {
		t.Fatalf("cross-market admin lot reserve err = %v, want insufficient", err)
	}
}

func TestPostgresPromoRedemptionConcurrentSameUserAndLastSlot(t *testing.T) {
	t.Run("same_user", func(t *testing.T) {
		store := newTestStore(t)
		ctx := context.Background()
		suffix := fmt.Sprintf("%d", time.Now().UnixNano())
		owner := newPromoPGUser(t, store, suffix, "race-owner")
		user := newPromoPGUser(t, store, suffix, "race-user")
		fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
		createPromoPGAt(t, store, owner.ID, "0123456789AB", 7, 5, fixed.Add(time.Hour))
		svc := &credits.Service{Store: store, Now: func() time.Time { return fixed }}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = svc.RedeemPromo(ctx, credits.RedeemPromoInput{
					UserID: user.ID, ActorRole: domain.UserRoleUser, Code: "0123456789AB",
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
				t.Fatalf("unexpected same-user race error: %v", err)
			}
		}
		if success != 1 || already != 1 {
			t.Fatalf("success=%d already=%d, want 1/1", success, already)
		}
		conn, err := connectForTest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		for _, query := range []string{
			`SELECT count(*) FROM credit_lots WHERE user_id=$1 AND source='promo'`,
			`SELECT count(*) FROM credit_ledger_entries WHERE user_id=$1 AND kind='grant'`,
			`SELECT count(*) FROM promo_code_activations WHERE user_id=$1`,
			`SELECT count(*) FROM operator_audit_events WHERE actor_user_id=$1 AND action='promo.code.activate'`,
		} {
			if got := pgCount(t, conn, query, string(user.ID)); got != 1 {
				t.Fatalf("same-user race rows for %q = %d, want 1", query, got)
			}
		}
	})

	t.Run("last_slot", func(t *testing.T) {
		store := newTestStore(t)
		ctx := context.Background()
		suffix := fmt.Sprintf("%d", time.Now().UnixNano())
		owner := newPromoPGUser(t, store, suffix, "last-owner")
		one := newPromoPGUser(t, store, suffix, "last-one")
		two := newPromoPGUser(t, store, suffix, "last-two")
		fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
		promo := createPromoPGAt(t, store, owner.ID, "0123456789AC", 6, 1, fixed.Add(time.Hour))
		svc := &credits.Service{Store: store, Now: func() time.Time { return fixed }}
		users := []domain.UserID{one.ID, two.ID}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range users {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = svc.RedeemPromo(ctx, credits.RedeemPromoInput{
					UserID: users[i], ActorRole: domain.UserRoleUser, Code: "0123456789AC",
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
		conn, err := connectForTest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		if got := pgCount(t, conn, `SELECT count(*) FROM credit_lots WHERE source='promo'`); got != 1 {
			t.Fatalf("last-slot promo lots = %d, want 1", got)
		}
		if got := pgCount(t, conn, `SELECT count(*) FROM promo_code_activations WHERE promo_code_id=$1`, promo.ID); got != 1 {
			t.Fatalf("last-slot activations = %d, want 1", got)
		}
		if got := pgCount(t, conn, `SELECT activations_used FROM promo_codes WHERE id=$1`, promo.ID); got != 1 {
			t.Fatalf("last-slot counter = %d, want 1", got)
		}
		if got := pgCount(t, conn, `SELECT count(*) FROM operator_audit_events WHERE action='promo.code.activate'`); got != 1 {
			t.Fatalf("last-slot activation audits = %d, want 1", got)
		}
	})
}

func TestPostgresPromoRedemptionRollsBackEveryInsertFailure(t *testing.T) {
	for _, tc := range []struct{ name, table string }{
		{"lot", "credit_lots"},
		{"ledger", "credit_ledger_entries"},
		{"activation", "promo_code_activations"},
		{"audit", "operator_audit_events"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t)
			ctx := context.Background()
			suffix := fmt.Sprintf("%d", time.Now().UnixNano())
			owner := newPromoPGUser(t, store, suffix, "fail-owner")
			user := newPromoPGUser(t, store, suffix, "fail-user")
			fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
			promo := createPromoPGAt(t, store, owner.ID, "0123456789AD", 4, 1, fixed.Add(time.Hour))
			svc := &credits.Service{Store: store, Now: func() time.Time { return fixed }}
			conn, err := connectForTest(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close(ctx) }()
			drop := installPromoFailureTrigger(t, conn, tc.table, tc.name)
			_, redeemErr := svc.RedeemPromo(ctx, credits.RedeemPromoInput{
				UserID: user.ID, ActorRole: domain.UserRoleUser, Code: "0123456789AD",
			})
			drop()
			if redeemErr == nil {
				t.Fatalf("redemption succeeded while %s insert was failing", tc.table)
			}
			if got := pgCount(t, conn, `SELECT count(*) FROM credit_lots WHERE user_id=$1 AND source='promo'`, string(user.ID)); got != 0 {
				t.Fatalf("failed %s insert left %d promo lots", tc.table, got)
			}
			if got := pgCount(t, conn, `SELECT count(*) FROM credit_ledger_entries WHERE user_id=$1 AND kind='grant'`, string(user.ID)); got != 0 {
				t.Fatalf("failed %s insert left %d grants", tc.table, got)
			}
			if got := pgCount(t, conn, `SELECT count(*) FROM promo_code_activations WHERE promo_code_id=$1`, promo.ID); got != 0 {
				t.Fatalf("failed %s insert left %d activations", tc.table, got)
			}
			if got := pgCount(t, conn, `SELECT count(*) FROM operator_audit_events WHERE action=$1 AND subject_id=$2`,
				domain.PromoActionCodeActivate, promo.ID); got != 0 {
				t.Fatalf("failed %s insert left %d activation audits", tc.table, got)
			}
			if got := pgCount(t, conn, `SELECT activations_used FROM promo_codes WHERE id=$1`, promo.ID); got != 0 {
				t.Fatalf("failed %s insert consumed the slot: activations_used=%d", tc.table, got)
			}
		})
	}
}
