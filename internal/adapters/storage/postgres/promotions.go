package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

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
