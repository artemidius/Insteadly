package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const promoCodeColumns = `id, code, points, activate_before, activation_limit,
	activations_used, created_by, created_at`

// CreatePromoCode inserts the immutable promo code and its audit row in one transaction.
// A duplicate generated code is reported as ErrConflict; every other failure rolls both
// rows back.
func (s *Store) CreatePromoCode(ctx context.Context, promo domain.PromoCode, audit domain.OperatorAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if promo.ID == "" || promo.Code == "" || promo.Points <= 0 || promo.ActivationLimit <= 0 ||
		promo.ActivationsUsed < 0 || promo.ActivationsUsed > promo.ActivationLimit ||
		promo.CreatedBy == "" || promo.ActivateBefore.IsZero() || promo.CreatedAt.IsZero() {
		return ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO promo_codes (`+promoCodeColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		promo.ID, promo.Code, promo.Points, promo.ActivateBefore.UTC(), promo.ActivationLimit,
		promo.ActivationsUsed, string(promo.CreatedBy), promo.CreatedAt.UTC()); err != nil {
		return fmt.Errorf("postgres: insert promo code: %w", mapPromoCodeConflict(err))
	}
	if err := insertOperatorAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func mapPromoCodeConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "promo_codes_code_unique" {
		return fmt.Errorf("%w: %s", ports.ErrConflict, pgErr.ConstraintName)
	}
	return err
}

// ListPromoCodes returns newest-first promo codes with the same stable cursor shape as
// the admin user list. It exposes no creator or activation rows beyond the count.
func (s *Store) ListPromoCodes(ctx context.Context, limit int, cursor string) ([]domain.PromoCode, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 25
	}
	args := []any{}
	where := ""
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		args = append(args, time.Unix(0, nanos).UTC(), cursor[i+1:])
		where = " WHERE (created_at, id) < ($1,$2)"
	}
	args = append(args, limit+1)
	query := `SELECT ` + promoCodeColumns + ` FROM promo_codes` + where +
		` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]domain.PromoCode, 0, limit)
	for rows.Next() {
		var (
			promo      domain.PromoCode
			id, code   string
			createdBy  string
			activateAt time.Time
			createdAt  time.Time
		)
		if err := rows.Scan(&id, &code, &promo.Points, &activateAt, &promo.ActivationLimit,
			&promo.ActivationsUsed, &createdBy, &createdAt); err != nil {
			return nil, "", err
		}
		promo.ID = id
		promo.Code = code
		promo.ActivateBefore = activateAt.UTC()
		promo.CreatedBy = domain.UserID(createdBy)
		promo.CreatedAt = createdAt.UTC()
		out = append(out, promo)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = strconv.FormatInt(last.CreatedAt.UnixNano(), 10) + ":" + last.ID
	}
	return out, next, nil
}

// RedeemPromo runs one locked user+promo transaction. The promo row lock serializes the
// last-slot race; the primary key and the deterministic ledger key are the durable replay
// fences. Any failure or conflict rolls back the slot claim and every row.
func (s *Store) RedeemPromo(ctx context.Context, in ports.PromoRedemptionRequest) (ports.PromoRedemptionResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if in.UserID == "" || in.Code == "" || in.Now == nil || in.Build == nil {
		return ports.PromoRedemptionResult{}, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var lockedUser string
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, string(in.UserID)).Scan(&lockedUser); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: user %s: %w", in.UserID, ports.ErrNotFound)
		}
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: lock user: %w", err)
	}
	var (
		promo      domain.PromoCode
		id, code   string
		createdBy  string
		activateAt time.Time
		createdAt  time.Time
	)
	if err := tx.QueryRow(ctx, `SELECT `+promoCodeColumns+` FROM promo_codes WHERE code = $1 FOR UPDATE`,
		in.Code).Scan(&id, &code, &promo.Points, &activateAt, &promo.ActivationLimit,
		&promo.ActivationsUsed, &createdBy, &createdAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ports.PromoRedemptionResult{}, ports.ErrPromoCodeInvalid
		}
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: lock promo code: %w", err)
	}
	promo.ID = id
	promo.Code = code
	promo.ActivateBefore = activateAt.UTC()
	promo.CreatedBy = domain.UserID(createdBy)
	promo.CreatedAt = createdAt.UTC()

	var activated bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM promo_code_activations WHERE promo_code_id = $1 AND user_id = $2)`,
		promo.ID, string(in.UserID)).Scan(&activated); err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: find promo activation: %w", err)
	}
	if activated {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	key := domain.PromoActivationLedgerKey(promo.ID, in.UserID)
	var ledgerExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM credit_ledger_entries WHERE idempotency_key = $1)`, key).Scan(&ledgerExists); err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: find promo ledger fence: %w", err)
	}
	if ledgerExists {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	now := in.Now().UTC()
	if !domain.PromoActivationOpen(promo.ActivateBefore, now) {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeExpired
	}
	tag, err := tx.Exec(ctx, `UPDATE promo_codes SET activations_used = activations_used + 1
		WHERE id = $1 AND activations_used < activation_limit AND activate_before > $2`,
		promo.ID, now)
	if err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: claim promo activation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeExhausted
	}
	promo.ActivationsUsed++
	plan, err := in.Build(now, promo)
	if err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if !promoPlanMatches(in.UserID, promo.ID, key, plan) {
		return ports.PromoRedemptionResult{}, ports.ErrInvalidInput
	}
	creditTx := &postgresCreditTx{ctx: ctx, tx: tx, userID: in.UserID}
	if err := creditTx.InsertLot(plan.Lot); err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
		}
		return ports.PromoRedemptionResult{}, err
	}
	if err := creditTx.InsertLedger(plan.Ledger); err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
		}
		return ports.PromoRedemptionResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO promo_code_activations
		(promo_code_id, user_id, activated_at, credit_lot_id) VALUES ($1,$2,$3,$4)`,
		plan.Activation.PromoCodeID, string(plan.Activation.UserID),
		plan.Activation.ActivatedAt.UTC(), string(plan.Activation.CreditLotID)); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ports.PromoRedemptionResult{}, fmt.Errorf("%w: %s", ports.ErrPromoCodeAlreadyActivated, pgErr.ConstraintName)
		}
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: insert promo activation: %w", err)
	}
	if err := insertOperatorAudit(ctx, tx, plan.Audit); err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("postgres: commit promo redemption: %w", err)
	}
	return ports.PromoRedemptionResult{Promo: promo, Plan: plan}, nil
}

// promoPlanMatches guards the core-built rows against a mismatched user/promo/key so a
// store bug cannot attach a grant to the wrong activation.
func promoPlanMatches(userID domain.UserID, promoID, key string, plan ports.PromoRedemptionPlan) bool {
	return plan.Lot.UserID == userID &&
		plan.Activation.PromoCodeID == promoID &&
		plan.Activation.UserID == userID &&
		plan.Activation.CreditLotID == plan.Lot.ID &&
		plan.Ledger.UserID == userID &&
		plan.Ledger.LotID == plan.Lot.ID &&
		plan.Ledger.IdempotencyKey == key &&
		plan.Audit.SubjectID == promoID
}
