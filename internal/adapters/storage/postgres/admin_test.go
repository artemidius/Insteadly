//go:build postgres

package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestAdminRoleSuspensionMigrationPersistenceAndAggregates(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	versions, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found19 := false
	for _, version := range versions {
		if version == 19 {
			found19 = true
		}
	}
	if !found19 {
		t.Fatalf("migration 19 not applied: %v", versions)
	}
	tables, err := store.TableCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 47 {
		t.Fatalf("table count = %d, want 47", tables)
	}

	suffix := time.Now().UnixNano()
	now := time.Now().UTC()
	owner, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-owner-%d", suffix), Email: fmt.Sprintf("admin-owner-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	target, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-target-%d", suffix), Email: fmt.Sprintf("admin-target-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if owner.Role != domain.UserRoleUser {
		t.Fatalf("new role = %q, want user", owner.Role)
	}
	legacy, err := store.CreateUser(ctx, fmt.Sprintf("admin-legacy-%d@example.test", suffix), "synthetic-not-a-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if legacy.Role != domain.UserRoleUser {
		t.Fatalf("legacy new role = %q, want user", legacy.Role)
	}
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", owner.ID, now); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	if _, err := store.SetUserRole(ctx, owner.ID, target.ID, domain.UserRoleAdmin, "admin", now); err != nil {
		t.Fatalf("SetUserRole: %v", err)
	}
	if _, err := store.SetUserSuspended(ctx, owner.ID, target.ID, true, "admin", now); err != nil {
		t.Fatalf("SetUserSuspended: %v", err)
	}
	// Identity sync preserves role and suspension.
	if _, err := store.UpdateFirebaseIdentity(ctx, target.ID, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-target-%d", suffix), Email: fmt.Sprintf("admin-target-%d@example.test", suffix),
		EmailVerified: true, PhoneNumber: "+99900000123", PhoneVerified: true,
	}); err != nil {
		t.Fatalf("UpdateFirebaseIdentity: %v", err)
	}
	stored, err := store.GetUser(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Role != domain.UserRoleAdmin || !stored.Suspended() {
		t.Fatalf("role/suspension after identity sync = %+v", stored)
	}

	agg, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-agg-%d", suffix), Email: fmt.Sprintf("admin-agg-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	practiceID := fmt.Sprintf("admin-practice-%d", suffix)
	cardID := fmt.Sprintf("admin-card-%d", suffix)
	requestID := fmt.Sprintf("admin-request-%d", suffix)
	candidateID := fmt.Sprintf("admin-candidate-%d", suffix)
	if _, err := conn.Exec(ctx, `INSERT INTO directory_practices
		(id, market_id, name, phone_e164, address_line1, postal_code, city, country_code, languages,
		 specialty_codes, opening_hours, source_name, source_url, source_license, last_verified_at,
		 verification_status, is_synthetic, version, created_at, updated_at)
		VALUES ($1,'at-vienna','Admin Aggregate Practice','+99900000001','1 Test Street','1010','Test City','AT',
		 ARRAY['de','en'], ARRAY['general_medicine'], '{}'::jsonb, 'Synthetic test directory fixture',
		 'https://example.invalid/synthetic-directory','Test fixture only', $2, 'verified', false, 1, $2, $2)`,
		practiceID, now); err != nil {
		t.Fatalf("insert practice: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_cards
		(id,user_id,market_id,locale,status,revision,target_mode,target_practice_id,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,'at-vienna','en','confirmed',1,'specific_practice',$3,1,'{}',$4,$4,$4)`,
		cardID, string(agg.ID), practiceID, now); err != nil {
		t.Fatalf("insert card: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_requests
		(id,card_id,user_id,market_id,locale,target_mode,target_practice_id,target_max_credit_spend,
		 call_language,authorization_attested,authorized_at,status,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,'at-vienna','en','specific_practice',$4,1,'de',true,$5,'confirmed',$5,$5,$5)`,
		requestID, cardID, string(agg.ID), practiceID, now); err != nil {
		t.Fatalf("insert request: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_request_candidates
		(id,request_id,practice_id,practice_snapshot,status,position,attempt_count,created_at)
		VALUES ($1,$2,$3,'{}'::jsonb,'selected',1,0,$4)`, candidateID, requestID, practiceID, now); err != nil {
		t.Fatalf("insert candidate: %v", err)
	}
	for i, started := range []bool{true, false} {
		if _, err := conn.Exec(ctx, `INSERT INTO call_attempts
			(id,request_id,user_id,candidate_id,practice_id,attempt_number,status,dial_practice,scheduled_for,started_at,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'{}'::jsonb,$8,$9,$8,$8)`,
			fmt.Sprintf("admin-attempt-%d-%d", suffix, i), requestID, string(agg.ID), candidateID, practiceID,
			i+1, map[bool]string{true: "finished", false: "cancelled"}[started], now,
			func() any {
				if started {
					return now
				}
				return nil
			}()); err != nil {
			t.Fatalf("insert attempt %d: %v", i, err)
		}
	}
	purchases := []struct {
		id, currency, status, mode string
		total, refund              int64
		paid                       bool
	}{
		{fmt.Sprintf("admin-live-eur-%d", suffix), "EUR", "paid", "live", 1000, 200, true},
		{fmt.Sprintf("admin-live-usd-%d", suffix), "USD", "paid", "live", 500, 0, true},
		{fmt.Sprintf("admin-test-eur-%d", suffix), "EUR", "paid", "test", 5000, 0, true},
		{fmt.Sprintf("admin-pending-eur-%d", suffix), "EUR", "checkout_pending", "live", 7000, 0, false},
	}
	for _, purchase := range purchases {
		var paidAt any
		if purchase.paid {
			paidAt = now
		}
		if _, err := conn.Exec(ctx, `INSERT INTO purchases
			(id,user_id,offer_id,offer_version,market_id,market_timezone,credits,validity_months,price_minor,currency,
			 tax_treatment,stripe_price_id,status,idempotency_key,created_at,updated_at,mode,amount_total_minor,
			 refunded_amount_minor,paid_at)
			VALUES ($1,$2,'calls-5','v1','at-vienna','Europe/Vienna',5,1,$3,$4,'inclusive','price_test',$5,$6,$7,$7,$8,$9,$10,$11)`,
			purchase.id, string(agg.ID), purchase.total, purchase.currency, purchase.status,
			purchase.id+"-key", now, purchase.mode, purchase.total, purchase.refund, paidAt); err != nil {
			t.Fatalf("insert purchase: %v", err)
		}
	}

	rows, _, err := store.ListAdminUsers(ctx, 100, "")
	if err != nil {
		t.Fatalf("ListAdminUsers: %v", err)
	}
	var summary *domain.AdminUserSummary
	for i := range rows {
		if rows[i].ID == agg.ID {
			summary = &rows[i]
		}
	}
	if summary == nil {
		t.Fatalf("aggregate user missing from %+v", rows)
	}
	if summary.CallsMade != 1 {
		t.Errorf("calls made = %d, want 1", summary.CallsMade)
	}
	want := []domain.MoneySpent{{Currency: "EUR", AmountMinor: 800}, {Currency: "USD", AmountMinor: 500}}
	if len(summary.MoneySpent) != 2 || summary.MoneySpent[0] != want[0] || summary.MoneySpent[1] != want[1] {
		t.Errorf("money spent = %+v, want %+v", summary.MoneySpent, want)
	}
	events, _, err := store.ListOperatorAudit(ctx, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("audit rows = %d, want 3", len(events))
	}
}

func TestAdminConcurrentDemotionsKeepOneEligibleAdmin(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	suffix := time.Now().UnixNano()
	first, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-race-a-%d", suffix), Email: fmt.Sprintf("admin-race-a-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-race-b-%d", suffix), Email: fmt.Sprintf("admin-race-b-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", first.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserRole(ctx, first.ID, second.ID, domain.UserRoleAdmin, "admin", now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 0, 2)
	var mu sync.Mutex
	for _, pair := range [][2]domain.UserID{{first.ID, second.ID}, {second.ID, first.ID}} {
		wg.Add(1)
		go func(actor, target domain.UserID) {
			defer wg.Done()
			_, err := store.SetUserRole(ctx, actor, target, domain.UserRoleUser, "admin", now)
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}(pair[0], pair[1])
	}
	wg.Wait()
	count, err := store.CountEligibleAdmins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("eligible admins = %d, want 1", count)
	}
	lastAdmin := 0
	for _, err := range errs {
		if err == nil {
			continue
		}
		if err == ports.ErrLastAdmin || (err != nil && err.Error() == ports.ErrLastAdmin.Error()) {
			lastAdmin++
			continue
		}
		t.Fatalf("unexpected concurrent error: %v", err)
	}
	if lastAdmin != 1 {
		t.Fatalf("last-admin errors = %d, want 1; errs=%v", lastAdmin, errs)
	}
}

func TestAdminConcurrentSuspensionsKeepOneEligibleAdmin(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	suffix := time.Now().UnixNano()
	first, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-suspend-race-a-%d", suffix), Email: fmt.Sprintf("admin-suspend-race-a-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("admin-suspend-race-b-%d", suffix), Email: fmt.Sprintf("admin-suspend-race-b-%d@example.test", suffix), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", first.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserRole(ctx, first.ID, second.ID, domain.UserRoleAdmin, "admin", now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 0, 2)
	var mu sync.Mutex
	for _, pair := range [][2]domain.UserID{{first.ID, second.ID}, {second.ID, first.ID}} {
		wg.Add(1)
		go func(actor, target domain.UserID) {
			defer wg.Done()
			_, err := store.SetUserSuspended(ctx, actor, target, true, "admin", now)
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}(pair[0], pair[1])
	}
	wg.Wait()
	count, err := store.CountEligibleAdmins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("eligible admins = %d, want 1", count)
	}
	success, lastAdmin := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case err == ports.ErrLastAdmin || (err != nil && err.Error() == ports.ErrLastAdmin.Error()):
			lastAdmin++
		default:
			t.Fatalf("unexpected concurrent suspension error: %v", err)
		}
	}
	if success != 1 || lastAdmin != 1 {
		t.Fatalf("success=%d lastAdmin=%d errs=%v", success, lastAdmin, errs)
	}
}
