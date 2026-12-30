package local

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var _ ports.AdminStore = (*Store)(nil)

// ListAdminUsers mirrors the Postgres aggregate definitions for local development:
// started call attempts count as calls made; live paid purchases count at recorded total
// less recorded refunds, grouped per currency.
func (s *Store) ListAdminUsers(ctx context.Context, limit int, cursor string) ([]domain.AdminUserSummary, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	s.authMu.RLock()
	users, err := s.readUsersLocked()
	s.authMu.RUnlock()
	if err != nil {
		return nil, "", err
	}
	s.callcardMu.RLock()
	calls, err := s.readCallCardLocked()
	s.callcardMu.RUnlock()
	if err != nil {
		return nil, "", err
	}
	s.creditsMu.RLock()
	credits, err := s.loadCreditState()
	s.creditsMu.RUnlock()
	if err != nil {
		return nil, "", err
	}
	var cursorAt time.Time
	var cursorID string
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		cursorAt, cursorID = time.Unix(0, nanos).UTC(), cursor[i+1:]
	}
	out := make([]domain.AdminUserSummary, 0, len(users))
	for _, record := range users {
		if record.Status == domain.UserDeletionRequested {
			continue
		}
		if cursor != "" {
			if record.CreatedAt.After(cursorAt) ||
				(record.CreatedAt.Equal(cursorAt) && record.ID >= cursorID) {
				continue
			}
		}
		summary := domain.AdminUserSummary{
			ID: domain.UserID(record.ID), Email: record.Email,
			Role: record.Role.Normalized(), Suspended: record.SuspendedAt != nil,
			CreatedAt: record.CreatedAt, MoneySpent: []domain.MoneySpent{},
		}
		for _, attempt := range calls.Attempts {
			if attempt.UserID == summary.ID && attempt.StartedAt != nil {
				summary.CallsMade++
			}
		}
		byCurrency := map[string]int64{}
		for _, purchase := range credits.Purchases {
			if purchase.UserID != summary.ID || purchase.Mode != domain.PaymentModeLive || purchase.PaidAt == nil {
				continue
			}
			total := purchase.PriceMinor
			if purchase.AmountTotalMinor != nil {
				total = *purchase.AmountTotalMinor
			}
			byCurrency[purchase.Currency] += total - purchase.RefundedAmountMinor
		}
		currencies := make([]string, 0, len(byCurrency))
		for currency := range byCurrency {
			currencies = append(currencies, currency)
		}
		sort.Strings(currencies)
		for _, currency := range currencies {
			summary.MoneySpent = append(summary.MoneySpent, domain.MoneySpent{Currency: currency, AmountMinor: byCurrency[currency]})
		}
		out = append(out, summary)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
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
	s.authMu.RLock()
	users, err := s.readUsersLocked()
	s.authMu.RUnlock()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, record := range users {
		if record.Role.Normalized() == domain.UserRoleAdmin &&
			record.Status != domain.UserDeletionRequested && record.SuspendedAt == nil {
			count++
		}
	}
	return count, nil
}

// SetUserRole changes a current account's role under the auth lock (local single-process
// approximation of the Postgres transaction) and appends its audit row.
func (s *Store) SetUserRole(ctx context.Context, actorID, targetID domain.UserID, role domain.UserRole, actorKind string, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !role.Valid() || targetID == "" {
		return false, ports.ErrInvalidInput
	}
	s.authMu.Lock()
	users, err := s.readUsersLocked()
	if err != nil {
		s.authMu.Unlock()
		return false, err
	}
	key, record, ok := currentUserRecord(users, string(targetID))
	if !ok {
		s.authMu.Unlock()
		return false, ports.ErrNotFound
	}
	if record.Role.Normalized() == role {
		s.authMu.Unlock()
		return false, nil
	}
	if role == domain.UserRoleUser {
		if err := localGuardLastAdmin(users, record); err != nil {
			s.authMu.Unlock()
			return false, err
		}
	}
	record.Role = role
	record.UpdatedAt = at.UTC()
	users[key] = record
	if err := s.writeUsersLocked(users); err != nil {
		s.authMu.Unlock()
		return false, err
	}
	s.authMu.Unlock()
	action, reason := domain.AdminActionRolePromote, domain.AdminReasonPromoted
	if role == domain.UserRoleUser {
		action, reason = domain.AdminActionRoleDemote, domain.AdminReasonDemoted
	}
	if err := s.appendAdminAudit(ctx, localAdminAudit(actorID, actorKind, action, targetID, reason, at)); err != nil {
		return false, err
	}
	return true, nil
}

// SetUserSuspended sets or clears the suspension marker and appends its audit row.
func (s *Store) SetUserSuspended(ctx context.Context, actorID, targetID domain.UserID, suspended bool, actorKind string, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if targetID == "" {
		return false, ports.ErrInvalidInput
	}
	s.authMu.Lock()
	users, err := s.readUsersLocked()
	if err != nil {
		s.authMu.Unlock()
		return false, err
	}
	key, record, ok := currentUserRecord(users, string(targetID))
	if !ok {
		s.authMu.Unlock()
		return false, ports.ErrNotFound
	}
	if (record.SuspendedAt != nil) == suspended {
		s.authMu.Unlock()
		return false, nil
	}
	if suspended {
		if err := localGuardLastAdmin(users, record); err != nil {
			s.authMu.Unlock()
			return false, err
		}
	}
	if suspended {
		t := at.UTC()
		record.SuspendedAt = &t
	} else {
		record.SuspendedAt = nil
	}
	record.UpdatedAt = at.UTC()
	users[key] = record
	if err := s.writeUsersLocked(users); err != nil {
		s.authMu.Unlock()
		return false, err
	}
	s.authMu.Unlock()
	action, reason := domain.AdminActionSuspend, domain.AdminReasonSuspended
	if !suspended {
		action, reason = domain.AdminActionUnsuspend, domain.AdminReasonUnsuspended
	}
	if err := s.appendAdminAudit(ctx, localAdminAudit(actorID, actorKind, action, targetID, reason, at)); err != nil {
		return false, err
	}
	return true, nil
}

// BootstrapAdmin grants the admin role only when no eligible admin exists.
func (s *Store) BootstrapAdmin(ctx context.Context, actorLabel, reason string, targetID domain.UserID, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if strings.TrimSpace(actorLabel) == "" || strings.TrimSpace(reason) == "" || targetID == "" {
		return false, ports.ErrInvalidInput
	}
	s.authMu.Lock()
	users, err := s.readUsersLocked()
	if err != nil {
		s.authMu.Unlock()
		return false, err
	}
	eligible := 0
	for _, record := range users {
		if record.Role.Normalized() == domain.UserRoleAdmin &&
			record.Status != domain.UserDeletionRequested && record.SuspendedAt == nil {
			eligible++
		}
	}
	if eligible > 0 {
		s.authMu.Unlock()
		return false, ports.ErrAdminForbidden
	}
	key, record, ok := currentUserRecord(users, string(targetID))
	if !ok {
		s.authMu.Unlock()
		return false, ports.ErrNotFound
	}
	if record.Role.Normalized() == domain.UserRoleAdmin {
		s.authMu.Unlock()
		return false, nil
	}
	record.Role = domain.UserRoleAdmin
	record.UpdatedAt = at.UTC()
	users[key] = record
	if err := s.writeUsersLocked(users); err != nil {
		s.authMu.Unlock()
		return false, err
	}
	s.authMu.Unlock()
	event := localAdminAudit(domain.UserID(""), "operator", domain.AdminActionRolePromote, targetID, domain.AdminReasonBootstrapped, at)
	if err := s.appendAdminAudit(ctx, event); err != nil {
		return false, err
	}
	return true, nil
}

func currentUserRecord(users map[string]localUser, id string) (string, localUser, bool) {
	for key, record := range users {
		if record.ID != id || record.Status == domain.UserDeletionRequested {
			continue
		}
		return key, record, true
	}
	return "", localUser{}, false
}

func localGuardLastAdmin(users map[string]localUser, target localUser) error {
	if target.Role.Normalized() != domain.UserRoleAdmin ||
		target.Status == domain.UserDeletionRequested || target.SuspendedAt != nil {
		return nil
	}
	count := 0
	for _, record := range users {
		if record.Role.Normalized() == domain.UserRoleAdmin &&
			record.Status != domain.UserDeletionRequested && record.SuspendedAt == nil {
			count++
		}
	}
	if count <= 1 {
		return ports.ErrLastAdmin
	}
	return nil
}

func localAdminAudit(actorID domain.UserID, actorKind, action string, targetID domain.UserID, reason string, at time.Time) domain.OperatorAuditEvent {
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

func (s *Store) appendAdminAudit(ctx context.Context, event domain.OperatorAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	return s.appendOperatorAuditLocked(event)
}
