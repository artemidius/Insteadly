//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func newPromoPGUser(t *testing.T, store interface {
	UpsertFirebaseUser(context.Context, domain.FirebaseUserInput) (domain.User, bool, error)
}, suffix, name string) domain.User {
	t.Helper()
	user, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID:   fmt.Sprintf("promo-%s-%s", name, suffix),
		Email:         fmt.Sprintf("promo-%s-%s@example.test", name, suffix),
		EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser %s: %v", name, err)
	}
	return user
}

func pgPromoAudit(actor domain.UserID, promoID string, at time.Time) domain.OperatorAuditEvent {
	return domain.OperatorAuditEvent{
		ID:          domain.NewOperatorAuditID(),
		OccurredAt:  at.UTC(),
		ActorKind:   "admin",
		ActorUserID: actor,
		ActorRole:   "admin",
		Action:      domain.PromoActionCodeCreate,
		SubjectType: domain.PromoSubjectType,
		SubjectID:   promoID,
		Outcome:     "allowed",
		ReasonCode:  domain.PromoReasonCodeCreated,
	}
}

func createPromoPG(t *testing.T, store interface {
	CreatePromoCode(context.Context, domain.PromoCode, domain.OperatorAuditEvent) error
}, actor domain.UserID, code string, limit int) domain.PromoCode {
	t.Helper()
	now := time.Now().UTC()
	promo := domain.PromoCode{
		ID:              domain.NewPromoCodeID(),
		Code:            code,
		Points:          100,
		ActivateBefore:  now.Add(24 * time.Hour),
		ActivationLimit: limit,
		ActivationsUsed: 0,
		CreatedBy:       actor,
		CreatedAt:       now,
	}
	if err := store.CreatePromoCode(context.Background(), promo, pgPromoAudit(actor, promo.ID, now)); err != nil {
		t.Fatalf("CreatePromoCode %s: %v", code, err)
	}
	return promo
}

func expectPGError(t *testing.T, err error, code, constraint string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected postgres error %s/%s, got nil", code, constraint)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want PgError", err)
	}
	if pgErr.Code != code {
		t.Fatalf("postgres code = %q, want %q (%v)", pgErr.Code, code, err)
	}
	if constraint != "" && pgErr.ConstraintName != constraint {
		t.Fatalf("constraint = %q, want %q (%v)", pgErr.ConstraintName, constraint, err)
	}
}

func TestPromoMigration0020SchemaAuditAndDuplicateCode(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	versions, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantVersions := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if !reflect.DeepEqual(versions, wantVersions) {
		t.Fatalf("applied migrations = %v, want %v", versions, wantVersions)
	}
	tables, err := store.TableCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 49 {
		t.Fatalf("table count = %d, want 49", tables)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner := newPromoPGUser(t, store, suffix, "owner")
	target := newPromoPGUser(t, store, suffix, "target")
	if owner.Role != domain.UserRoleUser || target.Role != domain.UserRoleUser {
		t.Fatalf("migrated roles = %q/%q, want user/user", owner.Role, target.Role)
	}
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", owner.ID, time.Now().UTC()); err != nil {
		t.Fatalf("BootstrapAdmin after 0020: %v", err)
	}
	storedOwner, err := store.GetUser(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedOwner.Role != domain.UserRoleAdmin || storedOwner.Suspended() {
		t.Fatalf("existing role/suspension shape changed: %+v", storedOwner)
	}

	code := "0123456789AB"
	promo := createPromoPG(t, store, owner.ID, code, 1)
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var promoRows, auditRows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM promo_codes WHERE code=$1`, code).Scan(&promoRows); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM operator_audit_events WHERE action=$1 AND subject_id=$2`,
		domain.PromoActionCodeCreate, promo.ID).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if promoRows != 1 || auditRows != 1 {
		t.Fatalf("promo/audit rows = %d/%d, want 1/1", promoRows, auditRows)
	}

	duplicate := promo
	duplicate.ID = domain.NewPromoCodeID()
	if err := store.CreatePromoCode(ctx, duplicate, pgPromoAudit(owner.ID, duplicate.ID, time.Now().UTC())); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate code err = %v, want conflict", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM promo_codes WHERE code=$1`, code).Scan(&promoRows); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM operator_audit_events WHERE action=$1 AND subject_id=$2`,
		domain.PromoActionCodeCreate, promo.ID).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if promoRows != 1 || auditRows != 1 {
		t.Fatalf("duplicate wrote rows: promos=%d audit=%d", promoRows, auditRows)
	}
}

func TestPromoActivationSchemaConstraintsAndPromoCreditLot(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner := newPromoPGUser(t, store, suffix, "lot-owner")
	target := newPromoPGUser(t, store, suffix, "lot-target")
	other := newPromoPGUser(t, store, suffix, "lot-other")
	promo := createPromoPG(t, store, owner.ID, "0123456789AB", 1)
	secondPromo := createPromoPG(t, store, owner.ID, "0123456789AC", 1)
	now := time.Now().UTC()

	purchaseID := fmt.Sprintf("promo-purchase-%s", suffix)
	if _, err := conn.Exec(ctx, `INSERT INTO purchases
		(id,user_id,offer_id,offer_version,market_id,market_timezone,credits,validity_months,
		 price_minor,currency,tax_treatment,stripe_price_id,status,idempotency_key,created_at,updated_at,mode)
		VALUES ($1,$2,'calls-5','v1','at-vienna','Europe/Vienna',5,1,399,'EUR','inclusive',
		 'price_test_promo','paid',$3,$4,$4,'test')`,
		purchaseID, string(owner.ID), purchaseID+"-key", now); err != nil {
		t.Fatalf("insert purchase: %v", err)
	}

	insertLot := func(id, source string, user domain.UserID, purchase any, grantedBy, grantReason string) error {
		_, err := conn.Exec(ctx, `INSERT INTO credit_lots
			(id,user_id,purchase_id,source,market_id,market_timezone,credits_granted,
			 expires_at,granted_by,grant_reason,created_at)
			VALUES ($1,$2,$3,$4,'at-vienna','Europe/Vienna',100,$5,$6,$7,$5)`,
			id, string(user), purchase, source, now.Add(48*time.Hour), grantedBy, grantReason)
		return err
	}
	if err := insertLot("promo-lot-purchase-"+suffix, "purchase", owner.ID, purchaseID, "", ""); err != nil {
		t.Fatalf("existing purchase-lot shape was rejected: %v", err)
	}
	if err := insertLot("promo-lot-admin-"+suffix, "admin_grant", owner.ID, nil, "operator", "test grant"); err != nil {
		t.Fatalf("existing admin-grant shape was rejected: %v", err)
	}
	if err := insertLot("promo-lot-a-"+suffix, "promo", target.ID, nil, "promo", "promo activation"); err != nil {
		t.Fatalf("promo credit lot was rejected: %v", err)
	}
	if err := insertLot("promo-lot-b-"+suffix, "promo", other.ID, nil, "promo", "promo activation"); err != nil {
		t.Fatalf("second promo credit lot: %v", err)
	}
	if err := insertLot("promo-lot-c-"+suffix, "promo", other.ID, nil, "promo", "promo activation"); err != nil {
		t.Fatalf("third promo credit lot: %v", err)
	}
	if err := insertLot("promo-lot-d-"+suffix, "promo", target.ID, nil, "promo", "promo activation"); err != nil {
		t.Fatalf("fourth promo credit lot: %v", err)
	}
	expectPGError(t, insertLot("promo-bad-shape-"+suffix, "promo", target.ID, nil, "", "missing actor"),
		"23514", "credit_lots_shape_check")
	expectPGError(t, insertLot("promo-bad-purchase-"+suffix, "promo", target.ID, purchaseID, "promo", "has purchase"),
		"23514", "credit_lots_shape_check")
	expectPGError(t, insertLot("promo-bad-source-"+suffix, "other", target.ID, nil, "promo", "bad source"),
		"23514", "")

	lotA := "promo-lot-a-" + suffix
	lotB := "promo-lot-b-" + suffix
	lotC := "promo-lot-c-" + suffix
	lotD := "promo-lot-d-" + suffix
	if _, err := conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		promo.ID, string(target.ID), now, lotA); err != nil {
		t.Fatalf("valid activation shape rejected: %v", err)
	}
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		promo.ID, string(target.ID), now, lotB)
	expectPGError(t, err, "23505", "promo_code_activations_pkey")
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		promo.ID, string(other.ID), now, lotA)
	expectPGError(t, err, "23505", "promo_code_activations_credit_lot_id_key")
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at) VALUES ($1,$2,$3)`,
		promo.ID, string(other.ID), now)
	expectPGError(t, err, "23502", "")
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		"missing-promo", string(target.ID), now, lotB)
	expectPGError(t, err, "23503", "promo_code_activations_promo_code_id_fkey")
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		promo.ID, "missing-user", now, lotC)
	expectPGError(t, err, "23503", "promo_code_activations_user_id_fkey")
	_, err = conn.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id,user_id,activated_at,credit_lot_id) VALUES ($1,$2,$3,$4)`,
		promo.ID, string(other.ID), now, "missing-lot")
	expectPGError(t, err, "23503", "promo_code_activations_credit_lot_id_fkey")

	_, err = conn.Exec(ctx, `UPDATE promo_codes SET activations_used=2 WHERE id=$1`, promo.ID)
	expectPGError(t, err, "23514", "promo_codes_activations_used_check")
	_, err = conn.Exec(ctx, `UPDATE promo_codes SET activations_used=-1 WHERE id=$1`, promo.ID)
	expectPGError(t, err, "23514", "promo_codes_activations_used_check")
	_, err = conn.Exec(ctx, `INSERT INTO promo_codes
		(id,code,points,activate_before,activation_limit,activations_used,created_by,created_at)
		VALUES ($1,$2,100,$3,1,0,$4,$3)`,
		"promo-bad-code", "bad-code", now, string(owner.ID))
	expectPGError(t, err, "23514", "promo_codes_code_format")
	_, err = conn.Exec(ctx, `INSERT INTO promo_codes
		(id,code,points,activate_before,activation_limit,activations_used,created_by,created_at)
		VALUES ($1,$2,100,$3,1,0,$4,$3)`,
		"promo-missing-creator-"+suffix, "0123456789AE", now, "missing-creator")
	expectPGError(t, err, "23503", "promo_codes_created_by_fkey")
	if secondPromo.ID == "" || lotD == "" {
		t.Fatal("unused fixture values")
	}
}
