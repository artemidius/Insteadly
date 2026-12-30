package credits

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/validity"
)

// RedeemPromoInput is the authenticated customer redemption request. The actor id comes
// from the session; the code is the only client-supplied value.
type RedeemPromoInput struct {
	UserID    domain.UserID
	ActorRole domain.UserRole
	Code      string
}

// RedeemPromoResult is the content-free success projection: granted points and the
// exclusive credit expiry. It never includes the code, promo id or internal lot id.
type RedeemPromoResult struct {
	CreditsGranted int
	ExpiresAt      time.Time
}

// RedeemPromo validates the submitted code and executes the single redemption
// transaction. The store owns the user+promo locks and commit/rollback; this service owns
// normalization, the 12-month exclusive UTC expiry, the fixed audit/ledger construction
// and stable error mapping.
func (s *Service) RedeemPromo(ctx context.Context, in RedeemPromoInput) (RedeemPromoResult, error) {
	if s == nil || s.Store == nil {
		return RedeemPromoResult{}, ports.ErrCreditsUnavailable
	}
	if in.UserID == "" {
		return RedeemPromoResult{}, ports.ErrInvalidInput
	}
	code, ok := domain.NormalizePromoCode(in.Code)
	if !ok {
		return RedeemPromoResult{}, ports.ErrPromoCodeInvalid
	}
	role := in.ActorRole.Normalized()
	var result RedeemPromoResult
	_, err := s.Store.RedeemPromo(ctx, ports.PromoRedemptionRequest{
		UserID: in.UserID,
		Code:   code,
		Now:    s.now,
		Build: func(now time.Time, promo domain.PromoCode) (ports.PromoRedemptionPlan, error) {
			now = now.UTC()
			expiresAt, err := validity.ExpiresAt(now, domain.PromoGlobalMarketTimezone, domain.PromoCreditsValidityMonths)
			if err != nil {
				return ports.PromoRedemptionPlan{}, err
			}
			lot, err := domain.NewPromoCreditLot(in.UserID, promo, now, expiresAt)
			if err != nil {
				return ports.PromoRedemptionPlan{}, err
			}
			ledger := domain.CreditLedgerEntry{
				ID:             domain.NewCreditLedgerEntryID(),
				UserID:         in.UserID,
				LotID:          lot.ID,
				Kind:           domain.CreditGrant,
				Credits:        promo.Points,
				Actor:          domain.PromoGrantActor,
				Reason:         domain.PromoGrantReason,
				IdempotencyKey: domain.PromoActivationLedgerKey(promo.ID, in.UserID),
				CreatedAt:      now,
			}
			activation := domain.PromoCodeActivation{
				PromoCodeID: promo.ID,
				UserID:      in.UserID,
				ActivatedAt: now,
				CreditLotID: lot.ID,
			}
			audit := domain.OperatorAuditEvent{
				ID:          domain.NewOperatorAuditID(),
				OccurredAt:  now,
				ActorKind:   domain.PromoActorKindOwner,
				ActorUserID: in.UserID,
				ActorRole:   string(role),
				Action:      domain.PromoActionCodeActivate,
				SubjectType: domain.PromoSubjectType,
				SubjectID:   promo.ID,
				Outcome:     "allowed",
				ReasonCode:  domain.PromoReasonCodeActivated,
			}
			result = RedeemPromoResult{CreditsGranted: promo.Points, ExpiresAt: expiresAt}
			return ports.PromoRedemptionPlan{
				Lot: lot, Ledger: ledger, Activation: activation, Audit: audit,
			}, nil
		},
	})
	if err != nil {
		return RedeemPromoResult{}, err
	}
	return result, nil
}
