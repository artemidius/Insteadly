package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// AdminStore is the storage contract for the admin Users tab and account role/suspension
// mutations. Role and suspension changes write one content-free operator audit row in the
// same transaction as the mutation; an idempotent no-op writes no row.
type AdminStore interface {
	// ListAdminUsers returns current (not deletion-requested) accounts ordered by
	// registration date descending, including suspended ones, with aggregate stats.
	ListAdminUsers(ctx context.Context, limit int, cursor string) ([]domain.AdminUserSummary, string, error)
	// SetUserRole atomically changes the role. It refuses to remove the last eligible
	// admin. actorKind is "admin" for the HTTP path and "operator" for the CLI.
	SetUserRole(ctx context.Context, actorID, targetID domain.UserID, role domain.UserRole, actorKind string, at time.Time) (bool, error)
	// SetUserSuspended atomically sets or clears the suspension marker. It refuses to
	// suspend the last eligible admin.
	SetUserSuspended(ctx context.Context, actorID, targetID domain.UserID, suspended bool, actorKind string, at time.Time) (bool, error)
	// CountEligibleAdmins counts role admin, lifecycle active and unsuspended accounts.
	CountEligibleAdmins(ctx context.Context) (int, error)
	// BootstrapAdmin grants the admin role only when no eligible admin exists. It is
	// the documented recovery path and writes an operator-kind audit row.
	BootstrapAdmin(ctx context.Context, actorLabel, reason string, targetID domain.UserID, at time.Time) (bool, error)
	// CreatePromoCode atomically inserts one promo code and its audit row. A duplicate
	// code returns ErrConflict; no promo or audit row is left behind on failure.
	CreatePromoCode(ctx context.Context, promo domain.PromoCode, audit domain.OperatorAuditEvent) error
	// ListPromoCodes returns promo codes newest first with a stable opaque cursor. It
	// exposes no activation rows.
	ListPromoCodes(ctx context.Context, limit int, cursor string) ([]domain.PromoCode, string, error)
}
