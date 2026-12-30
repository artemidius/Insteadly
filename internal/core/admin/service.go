// Package admin owns the account role and suspension use case. It is the only authority
// for admin mutations and the Users-tab projection; the HTTP layer validates and maps
// errors, and the store performs the final last-admin guard atomically with the audit row.
package admin

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Service is the admin account-management use case.
type Service struct {
	Store ports.AdminStore
	Users ports.AuthStore
	Now   func() time.Time
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// ListUsers verifies the actor and returns one bounded page of current users.
func (s *Service) ListUsers(ctx context.Context, actorID domain.UserID, limit int, cursor string) ([]domain.AdminUserSummary, string, error) {
	if s == nil || s.Store == nil || s.Users == nil {
		return nil, "", ports.ErrAdminForbidden
	}
	if err := s.requireAdmin(ctx, actorID); err != nil {
		return nil, "", err
	}
	return s.Store.ListAdminUsers(ctx, limit, cursor)
}

// Promote sets the target role to admin. Promoting an existing admin is a no-op.
func (s *Service) Promote(ctx context.Context, actorID, targetID domain.UserID) error {
	if err := s.prepare(ctx, actorID, targetID, true); err != nil {
		return err
	}
	_, err := s.Store.SetUserRole(ctx, actorID, targetID, domain.UserRoleAdmin, "admin", s.now())
	return err
}

// Demote sets the target role to user; self-demotion is refused.
func (s *Service) Demote(ctx context.Context, actorID, targetID domain.UserID) error {
	if err := s.prepare(ctx, actorID, targetID, false); err != nil {
		return err
	}
	_, err := s.Store.SetUserRole(ctx, actorID, targetID, domain.UserRoleUser, "admin", s.now())
	return err
}

// Suspend sets the target's suspension marker; self-suspension is refused.
func (s *Service) Suspend(ctx context.Context, actorID, targetID domain.UserID) error {
	if err := s.prepare(ctx, actorID, targetID, false); err != nil {
		return err
	}
	_, err := s.Store.SetUserSuspended(ctx, actorID, targetID, true, "admin", s.now())
	return err
}

// Unsuspend clears the target's suspension marker.
func (s *Service) Unsuspend(ctx context.Context, actorID, targetID domain.UserID) error {
	if err := s.prepare(ctx, actorID, targetID, true); err != nil {
		return err
	}
	_, err := s.Store.SetUserSuspended(ctx, actorID, targetID, false, "admin", s.now())
	return err
}

// prepare checks the actor is an eligible admin and applies the self-action rule. Self
// promotion is allowed as a no-op; self-demotion and self-suspension are conflicts.
func (s *Service) prepare(ctx context.Context, actorID, targetID domain.UserID, allowSelf bool) error {
	if s == nil || s.Store == nil || s.Users == nil {
		return ports.ErrAdminForbidden
	}
	if err := s.requireAdmin(ctx, actorID); err != nil {
		return err
	}
	if targetID == "" {
		return ports.ErrNotFound
	}
	if actorID == targetID && !allowSelf {
		return ports.ErrSelfAction
	}
	return nil
}

func (s *Service) requireAdmin(ctx context.Context, actorID domain.UserID) error {
	if actorID == "" {
		return ports.ErrAdminForbidden
	}
	user, err := s.Users.GetUser(ctx, actorID)
	if err != nil {
		return ports.ErrAdminForbidden
	}
	if user.Role.Normalized() != domain.UserRoleAdmin ||
		user.Status != domain.UserActive || user.Suspended() {
		return ports.ErrAdminForbidden
	}
	return nil
}

// GrantFromCLI grants the admin role from the operator CLI. Bootstrap is allowed only
// when no eligible admin exists; otherwise actorID must be an eligible admin. The CLI
// requires an explicit actor label and reason, but only fixed audit codes are stored.
func (s *Service) GrantFromCLI(ctx context.Context, targetID, actorID domain.UserID, actorLabel, reason string, bootstrap bool) error {
	if s == nil || s.Store == nil || s.Users == nil {
		return ports.ErrAdminForbidden
	}
	if targetID == "" || actorLabel == "" || reason == "" {
		return ports.ErrInvalidInput
	}
	if bootstrap {
		_, err := s.Store.BootstrapAdmin(ctx, actorLabel, reason, targetID, s.now())
		return err
	}
	if err := s.requireAdmin(ctx, actorID); err != nil {
		return err
	}
	_, err := s.Store.SetUserRole(ctx, actorID, targetID, domain.UserRoleAdmin, "operator", s.now())
	return err
}
