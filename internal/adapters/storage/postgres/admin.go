package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// adminMutationLockID serializes admin role/suspension mutations so the last-eligible-admin
// count and the mutation+audit happen against one consistent view. It is a separate key
// from the migration lock.
const adminMutationLockID int64 = 0x1dea_0019

var _ ports.AdminStore = (*Store)(nil)

// ListAdminUsers returns current accounts (not deletion-requested) ordered by registration
// date with aggregate calls-made and per-currency live net spend in one bounded query.
func (s *Store) ListAdminUsers(ctx context.Context, limit int, cursor string) ([]domain.AdminUserSummary, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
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
		where = " AND (u.created_at, u.id) < ($1,$2)"
	}
	args = append(args, limit+1)
	query := `
		SELECT u.id, u.email, u.role, u.suspended_at, u.created_at,
		       (SELECT count(*) FROM call_attempts a
		         WHERE a.user_id = u.id AND a.started_at IS NOT NULL),
		       COALESCE((
		         SELECT jsonb_agg(jsonb_build_object('currency', m.currency, 'amount_minor', m.net) ORDER BY m.currency)
		         FROM (
		           SELECT p.currency,
		                  sum(COALESCE(p.amount_total_minor, p.price_minor) - p.refunded_amount_minor)::bigint AS net
		           FROM purchases p
		           WHERE p.user_id = u.id AND p.mode = 'live' AND p.paid_at IS NOT NULL
		           GROUP BY p.currency
		         ) m
		       ), '[]'::jsonb)
		FROM users u
		WHERE u.status <> 'deletion_requested'` + where + `
		ORDER BY u.created_at DESC, u.id DESC
		LIMIT $` + strconv.Itoa(len(args)) + ``
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]domain.AdminUserSummary, 0, limit)
	for rows.Next() {
		var (
			summary     domain.AdminUserSummary
			id          string
			role        string
			suspendedAt *time.Time
			money       []byte
			calls       int64
		)
		if err := rows.Scan(&id, &summary.Email, &role, &suspendedAt, &summary.CreatedAt, &calls, &money); err != nil {
			return nil, "", err
		}
		summary.ID = domain.UserID(id)
		summary.Role = domain.UserRole(role).Normalized()
		summary.Suspended = suspendedAt != nil
		summary.CallsMade = int(calls)
		summary.MoneySpent = []domain.MoneySpent{}
		if len(money) > 0 {
			if err := json.Unmarshal(money, &summary.MoneySpent); err != nil {
				return nil, "", err
			}
		}
		out = append(out, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = strconv.FormatInt(last.CreatedAt.UnixNano(), 10) + ":" + string(last.ID)
	}
	return out, next, nil
}

// CountEligibleAdmins counts role admin, lifecycle active and unsuspended accounts.
func (s *Store) CountEligibleAdmins(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users
		WHERE role = 'admin' AND status = 'active' AND suspended_at IS NULL`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// SetUserRole changes one current account's role atomically with its audit row.
func (s *Store) SetUserRole(ctx context.Context, actorID, targetID domain.UserID, role domain.UserRole, actorKind string, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !role.Valid() || targetID == "" {
		return false, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminMutationLockID); err != nil {
		return false, err
	}
	existing, err := lockAdminTarget(ctx, tx, targetID)
	if err != nil {
		return false, err
	}
	if existing.Role == role {
		return false, nil
	}
	if role == domain.UserRoleUser {
		if err := guardLastEligibleAdmin(ctx, tx, existing); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET role=$2, updated_at=$3 WHERE id=$1`,
		string(targetID), string(role), at.UTC()); err != nil {
		return false, err
	}
	action, reason := domain.AdminActionRolePromote, domain.AdminReasonPromoted
	if role == domain.UserRoleUser {
		action, reason = domain.AdminActionRoleDemote, domain.AdminReasonDemoted
	}
	if err := insertOperatorAudit(ctx, tx, adminAudit(actorID, actorKind, action, targetID, reason, at)); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// SetUserSuspended sets or clears the suspension marker atomically with its audit row.
func (s *Store) SetUserSuspended(ctx context.Context, actorID, targetID domain.UserID, suspended bool, actorKind string, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if targetID == "" {
		return false, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminMutationLockID); err != nil {
		return false, err
	}
	existing, err := lockAdminTarget(ctx, tx, targetID)
	if err != nil {
		return false, err
	}
	if existing.Suspended() == suspended {
		return false, nil
	}
	if suspended {
		if err := guardLastEligibleAdmin(ctx, tx, existing); err != nil {
			return false, err
		}
	}
	var marker any
	if suspended {
		marker = at.UTC()
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET suspended_at=$2, updated_at=$3 WHERE id=$1`,
		string(targetID), marker, at.UTC()); err != nil {
		return false, err
	}
	action, reason := domain.AdminActionSuspend, domain.AdminReasonSuspended
	if !suspended {
		action, reason = domain.AdminActionUnsuspend, domain.AdminReasonUnsuspended
	}
	if err := insertOperatorAudit(ctx, tx, adminAudit(actorID, actorKind, action, targetID, reason, at)); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// BootstrapAdmin grants the admin role only when no eligible admin exists. It is the
// documented recovery path; it never unsuspends a target.
func (s *Store) BootstrapAdmin(ctx context.Context, actorLabel, reason string, targetID domain.UserID, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if strings.TrimSpace(actorLabel) == "" || strings.TrimSpace(reason) == "" || targetID == "" {
		return false, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminMutationLockID); err != nil {
		return false, err
	}
	var eligible int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users
		WHERE role = 'admin' AND status = 'active' AND suspended_at IS NULL`).Scan(&eligible); err != nil {
		return false, err
	}
	if eligible > 0 {
		return false, ports.ErrAdminForbidden
	}
	existing, err := lockAdminTarget(ctx, tx, targetID)
	if err != nil {
		return false, err
	}
	if existing.Role == domain.UserRoleAdmin {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET role='admin', updated_at=$2 WHERE id=$1`,
		string(targetID), at.UTC()); err != nil {
		return false, err
	}
	event := adminAudit(domain.UserID(""), "operator", domain.AdminActionRolePromote, targetID, domain.AdminReasonBootstrapped, at)
	if err := insertOperatorAudit(ctx, tx, event); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func lockAdminTarget(ctx context.Context, tx pgx.Tx, targetID domain.UserID) (domain.User, error) {
	var (
		user        domain.User
		id, role    string
		status      string
		suspendedAt *time.Time
	)
	err := tx.QueryRow(ctx, `SELECT id, role, status, suspended_at FROM users WHERE id=$1 FOR UPDATE`,
		string(targetID)).Scan(&id, &role, &status, &suspendedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.User{}, err
	}
	if domain.UserStatus(status) == domain.UserDeletionRequested {
		return domain.User{}, ports.ErrNotFound
	}
	user.ID = domain.UserID(id)
	user.Role = domain.UserRole(role).Normalized()
	user.Status = domain.UserStatus(status)
	user.SuspendedAt = suspendedAt
	return user, nil
}

// guardLastEligibleAdmin refuses a mutation that would leave no eligible admin.
func guardLastEligibleAdmin(ctx context.Context, tx pgx.Tx, target domain.User) error {
	if target.Role != domain.UserRoleAdmin || target.Status != domain.UserActive || target.Suspended() {
		return nil
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users
		WHERE role = 'admin' AND status = 'active' AND suspended_at IS NULL`).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return ports.ErrLastAdmin
	}
	return nil
}

func adminAudit(actorID domain.UserID, actorKind, action string, targetID domain.UserID, reason string, at time.Time) domain.OperatorAuditEvent {
	role := ""
	if actorKind == "admin" {
		role = "admin"
	}
	return domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: at.UTC(),
		ActorKind: actorKind, ActorUserID: actorID, ActorRole: role,
		Action: action, SubjectType: "user", SubjectID: string(targetID),
		Outcome: "allowed", ReasonCode: reason,
	}
}
