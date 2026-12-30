package admin

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// promoGenerationAttempts bounds the code-uniqueness retry. Each attempt asks the store
// to insert the promo and its audit row atomically, so a collision leaves nothing behind.
const promoGenerationAttempts = 5

// CreatePromoInput is the server-validated promo-code creation input. The code itself is
// never client-supplied.
type CreatePromoInput struct {
	Points          int
	ActivateBefore  string
	ActivationLimit *int
}

// ListPromoCodes verifies the actor and returns one bounded newest-first page.
func (s *Service) ListPromoCodes(ctx context.Context, actorID domain.UserID, limit int, cursor string) ([]domain.PromoCode, string, error) {
	if s == nil || s.Store == nil || s.Users == nil {
		return nil, "", ports.ErrAdminForbidden
	}
	if err := s.requireAdmin(ctx, actorID); err != nil {
		return nil, "", err
	}
	return s.Store.ListPromoCodes(ctx, limit, cursor)
}

// CreatePromoCode validates the admin input, generates the immutable code and retries the
// whole store attempt on a code-uniqueness conflict.
func (s *Service) CreatePromoCode(ctx context.Context, actorID domain.UserID, input CreatePromoInput) (domain.PromoCode, error) {
	if s == nil || s.Store == nil || s.Users == nil {
		return domain.PromoCode{}, ports.ErrAdminForbidden
	}
	if err := s.requireAdmin(ctx, actorID); err != nil {
		return domain.PromoCode{}, err
	}
	if input.Points <= 0 || input.Points > math.MaxInt32 {
		return domain.PromoCode{}, ports.ErrInvalidInput
	}
	limit := 1
	if input.ActivationLimit != nil {
		limit = *input.ActivationLimit
	}
	if limit <= 0 || limit > math.MaxInt32 {
		return domain.PromoCode{}, ports.ErrInvalidInput
	}
	deadline, err := domain.ParsePromoActivateBefore(input.ActivateBefore)
	if err != nil {
		return domain.PromoCode{}, ports.ErrInvalidInput
	}
	now := s.now()
	if !domain.PromoActivationOpen(deadline, now) {
		return domain.PromoCode{}, ports.ErrInvalidInput
	}
	for attempt := 0; attempt < promoGenerationAttempts; attempt++ {
		code, err := domain.NewPromoCode()
		if err != nil {
			return domain.PromoCode{}, err
		}
		promo := domain.PromoCode{
			ID:              domain.NewPromoCodeID(),
			Code:            code,
			Points:          input.Points,
			ActivateBefore:  deadline,
			ActivationLimit: limit,
			ActivationsUsed: 0,
			CreatedBy:       actorID,
			CreatedAt:       now,
		}
		if err := s.Store.CreatePromoCode(ctx, promo, promoCodeAudit(actorID, promo.ID, now)); err != nil {
			if errors.Is(err, ports.ErrConflict) {
				continue
			}
			return domain.PromoCode{}, err
		}
		return promo, nil
	}
	return domain.PromoCode{}, errors.New("promo code generation attempts exhausted")
}

func promoCodeAudit(actorID domain.UserID, promoID string, at time.Time) domain.OperatorAuditEvent {
	return domain.OperatorAuditEvent{
		ID:          domain.NewOperatorAuditID(),
		OccurredAt:  at.UTC(),
		ActorKind:   "admin",
		ActorUserID: actorID,
		ActorRole:   "admin",
		Action:      domain.PromoActionCodeCreate,
		SubjectType: domain.PromoSubjectType,
		SubjectID:   promoID,
		Outcome:     "allowed",
		ReasonCode:  domain.PromoReasonCodeCreated,
	}
}
