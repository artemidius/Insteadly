package credits

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// WithdrawalRequestInput is an authenticated owner's request against one purchase.
// Amounts, credits and Stripe identifiers are never client input.
type WithdrawalRequestInput struct {
	UserID         domain.UserID
	PurchaseID     domain.PurchaseID
	IdempotencyKey string
}

// OperatorWithdrawalInput records an equivalent email/post request after the operator
// verified ownership through the registered email and purchase reference.
type OperatorWithdrawalInput struct {
	UserID         domain.UserID
	PurchaseID     domain.PurchaseID
	Source         domain.WithdrawalSource
	Evidence       string
	Actor          string
	Reason         string
	IdempotencyKey string
}

// WithdrawalDecisionInput is an explicit operator approval/rejection action.
type WithdrawalDecisionInput struct {
	UserID         domain.UserID
	RequestID      domain.WithdrawalRequestID
	Actor          string
	Reason         string
	IdempotencyKey string
}

// ProviderRefundInput records a provider refund result through the withdrawal service.
// PR2 exposes no provider call; PR3's refund adapter/webhook will feed provider-confirmed
// results here. Amount and currency are compared with the approved request.
type ProviderRefundInput struct {
	UserID            domain.UserID
	RequestID         domain.WithdrawalRequestID
	ProviderRefundID  string
	AmountMinor       int64
	Currency          string
	Status            string
	ProviderCreatedAt *time.Time
	Actor             string
	Reason            string
	IdempotencyKey    string
}

// WithdrawalRefundInput is the explicit operator execution action. It is separate from
// approval and requires Confirm so a mistaken or scripted invocation cannot move money.
// The amount and currency are never input: the approved request supplies them and the
// provider idempotency key is derived from the request id by the adapter.
type WithdrawalRefundInput struct {
	UserID         domain.UserID
	RequestID      domain.WithdrawalRequestID
	Actor          string
	Reason         string
	IdempotencyKey string
	Confirm        bool
}

type withdrawalCreateInput struct {
	userID         domain.UserID
	purchaseID     domain.PurchaseID
	source         domain.WithdrawalSource
	evidence       string
	actor          string
	actorKind      string
	reason         string
	idempotencyKey string
}

func withdrawalRequestAudit(audit, reason, key string) error {
	return requireAudit(audit, reason, key)
}

func (s *Service) requireWithdrawalGate() error {
	if !s.WithdrawalsOpen() {
		return ports.ErrWithdrawalsClosed
	}
	return nil
}

// SubmitWithdrawal creates the owner's withdrawal request, durable receipt and hold.
// The purchase is looked up by both the locked user and the purchase id, so a cross-user
// id is not found. A duplicate idempotency key returns the same request/receipt.
func (s *Service) SubmitWithdrawal(ctx context.Context, in WithdrawalRequestInput) (domain.WithdrawalRequest, bool, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, false, err
	}
	if in.UserID == "" || in.PurchaseID == "" {
		return domain.WithdrawalRequest{}, false, ports.ErrInvalidInput
	}
	return s.createWithdrawal(ctx, withdrawalCreateInput{
		userID: in.UserID, purchaseID: in.PurchaseID, source: domain.WithdrawalSourceAccount,
		actor: string(in.UserID), actorKind: "owner", reason: "owner withdrawal request",
		idempotencyKey: in.IdempotencyKey,
	})
}

// RecordOperatorWithdrawal records an email/post request with operator evidence. It uses
// the same records, hold and eligibility workflow as the account route.
func (s *Service) RecordOperatorWithdrawal(ctx context.Context, in OperatorWithdrawalInput) (domain.WithdrawalRequest, bool, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, false, err
	}
	if in.Source != domain.WithdrawalSourceEmail && in.Source != domain.WithdrawalSourcePost {
		return domain.WithdrawalRequest{}, false, ports.ErrInvalidInput
	}
	if strings.TrimSpace(in.Evidence) == "" {
		return domain.WithdrawalRequest{}, false, ports.ErrInvalidInput
	}
	if err := withdrawalRequestAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.WithdrawalRequest{}, false, err
	}
	if in.UserID == "" || in.PurchaseID == "" {
		return domain.WithdrawalRequest{}, false, ports.ErrInvalidInput
	}
	return s.createWithdrawal(ctx, withdrawalCreateInput{
		userID: in.UserID, purchaseID: in.PurchaseID, source: in.Source,
		evidence: strings.TrimSpace(in.Evidence), actor: strings.TrimSpace(in.Actor),
		actorKind: "operator", reason: strings.TrimSpace(in.Reason), idempotencyKey: in.IdempotencyKey,
	})
}

func withdrawalEligibility(p domain.Purchase, now time.Time, windowDays int) (domain.WithdrawalStatus, string, error) {
	switch p.Status {
	case domain.PurchasePaid, domain.PurchasePartiallyRefunded:
	case domain.PurchaseNeedsReview, domain.PurchaseChargebackOpen, domain.PurchaseChargebackWon,
		domain.PurchaseChargebackLost:
		return domain.WithdrawalManualReview, "manual review: purchase state " + string(p.Status), nil
	default:
		return "", "", ports.ErrConflict
	}
	if p.PaidAt == nil {
		return domain.WithdrawalManualReview, "manual review: paid instant unavailable", nil
	}
	deadline := p.PaidAt.Add(time.Duration(windowDays) * 24 * time.Hour)
	if now.After(deadline) {
		return domain.WithdrawalManualReview, "manual review: outside withdrawal window", nil
	}
	return domain.WithdrawalReceived, "", nil
}

func (s *Service) createWithdrawal(ctx context.Context, in withdrawalCreateInput) (domain.WithdrawalRequest, bool, error) {
	if strings.TrimSpace(in.idempotencyKey) == "" || len(in.idempotencyKey) > 200 {
		return domain.WithdrawalRequest{}, false, ports.ErrInvalidInput
	}
	now := s.now()
	var out domain.WithdrawalRequest
	duplicate := false
	err := s.Store.WithUserLock(ctx, in.userID, func(tx ports.CreditTx) error {
		purchase, err := tx.GetPurchase(in.purchaseID)
		if err != nil {
			return err
		}
		if !s.modeVisible(purchase) {
			return ports.ErrNotFound
		}
		if existing, ok, err := tx.FindWithdrawalRequestByIdempotencyKey(in.userID, in.idempotencyKey); err != nil {
			return err
		} else if ok {
			if existing.PurchaseID != in.purchaseID {
				return ports.ErrConflict
			}
			out = existing
			duplicate = true
			return nil
		}
		existing, err := tx.ListWithdrawalRequests(in.userID)
		if err != nil {
			return err
		}
		for _, req := range existing {
			if req.PurchaseID != in.purchaseID {
				continue
			}
			if req.Status.Active() {
				return ports.ErrConflict
			}
			// Refunded and closed_no_refund are final decisions: a repeated request must not
			// create a second receipt/refund. A rejected request may be re-requested with a
			// new client idempotency key (the UI shows the action only for that case).
			if req.Status == domain.WithdrawalRefunded || req.Status == domain.WithdrawalClosedNoRefund {
				return ports.ErrConflict
			}
		}
		status, reason, err := withdrawalEligibility(purchase, now, s.Withdrawals.WindowDays)
		if err != nil {
			return err
		}
		request := domain.WithdrawalRequest{
			ID: domain.NewWithdrawalRequestID(), UserID: in.userID, PurchaseID: in.purchaseID,
			ReceiptReference: domain.NewWithdrawalReceiptReference(), Source: in.source,
			SourceEvidence: in.evidence, Status: status, IdempotencyKey: in.idempotencyKey,
			PolicyVersion: s.Withdrawals.PolicyVersion, TermsVersion: s.Withdrawals.TermsVersion,
			CalculationVersion: s.Withdrawals.CalculationVersion, Currency: purchase.Currency,
			GrantedCredits: purchase.Credits, RequestedAt: now, LastActor: in.actor,
			LastReason: reason, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.InsertWithdrawalRequest(request); err != nil {
			return err
		}
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: request.ID, UserID: in.userID,
			Actor: in.actor, ActorKind: in.actorKind, Action: "requested", Reason: reason,
			CreatedAt: now,
		}); err != nil {
			return err
		}
		out = request
		return nil
	})
	return out, duplicate, err
}

func (s *Service) visibleWithdrawals(reqs []domain.WithdrawalRequest, purchases map[domain.PurchaseID]domain.Purchase) []domain.WithdrawalRequest {
	out := make([]domain.WithdrawalRequest, 0, len(reqs))
	for _, req := range reqs {
		if p, ok := purchases[req.PurchaseID]; ok && s.modeVisible(p) {
			out = append(out, req)
		}
	}
	return out
}

// WithdrawalRequests returns the owner's own withdrawal requests for the active mode, newest
// first. It is unavailable while the legal gate is closed.
func (s *Service) WithdrawalRequests(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return nil, err
	}
	var out []domain.WithdrawalRequest
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		reqs, err := tx.ListWithdrawalRequests(userID)
		if err != nil {
			return err
		}
		purchases, err := tx.ListPurchases(userID)
		if err != nil {
			return err
		}
		byID := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
		for _, p := range purchases {
			byID[p.ID] = p
		}
		out = s.visibleWithdrawals(reqs, byID)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// WithdrawalRequest returns one owner request or ErrNotFound for another user's or
// unknown id.
func (s *Service) WithdrawalRequest(ctx context.Context, userID domain.UserID, id domain.WithdrawalRequestID) (domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	var out domain.WithdrawalRequest
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		req, err := tx.GetWithdrawalRequest(id)
		if err != nil {
			return err
		}
		purchase, err := tx.GetPurchase(req.PurchaseID)
		if err != nil {
			return ports.ErrNotFound
		}
		if !s.modeVisible(purchase) {
			return ports.ErrNotFound
		}
		out = req
		return nil
	})
	return out, err
}

// WithdrawalEvents returns the append-only audit trail for the owner's requests.
func (s *Service) WithdrawalEvents(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequestEvent, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return nil, err
	}
	var out []domain.WithdrawalRequestEvent
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		events, err := tx.ListWithdrawalEvents(userID)
		if err != nil {
			return err
		}
		visible, err := s.visibleWithdrawalIDs(tx, userID)
		if err != nil {
			return err
		}
		for _, event := range events {
			if visible[event.RequestID] {
				out = append(out, event)
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) visibleWithdrawalIDs(tx ports.CreditTx, userID domain.UserID) (map[domain.WithdrawalRequestID]bool, error) {
	reqs, err := tx.ListWithdrawalRequests(userID)
	if err != nil {
		return nil, err
	}
	purchases, err := tx.ListPurchases(userID)
	if err != nil {
		return nil, err
	}
	byID := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
	for _, p := range purchases {
		byID[p.ID] = p
	}
	visible := map[domain.WithdrawalRequestID]bool{}
	for _, req := range s.visibleWithdrawals(reqs, byID) {
		visible[req.ID] = true
	}
	return visible, nil
}

// WithdrawalRefunds returns the local provider refund records for the owner.
func (s *Service) WithdrawalRefunds(ctx context.Context, userID domain.UserID) ([]domain.ProviderRefundRecord, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return nil, err
	}
	var out []domain.ProviderRefundRecord
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		records, err := tx.ListProviderRefundRecords(userID)
		if err != nil {
			return err
		}
		visible, err := s.visibleWithdrawalIDs(tx, userID)
		if err != nil {
			return err
		}
		for _, record := range records {
			if visible[record.RequestID] {
				out = append(out, record)
			}
		}
		return nil
	})
	return out, err
}

// withdrawalAmount is the deterministic pro-rata rule: floor(gross * unused / granted),
// capped by the remaining unrefunded gross. Integer arithmetic, no tax rate synthesis.
func withdrawalAmount(gross int64, unused, granted int, remaining int64) int64 {
	if gross <= 0 || unused <= 0 || granted <= 0 || remaining <= 0 {
		return 0
	}
	if unused > granted {
		unused = granted
	}
	product := new(big.Int).Mul(big.NewInt(gross), big.NewInt(int64(unused)))
	amount := new(big.Int).Quo(product, big.NewInt(int64(granted))).Int64()
	if amount > remaining {
		amount = remaining
	}
	if amount < 0 {
		return 0
	}
	return amount
}

// operatorIdempotencyReplay checks whether an operator decision key was already applied.
// A replay must target the same request, actor and allowed action; any other reuse is a
// conflict. The key is stored on the append-only event and deduped uniquely by durable
// storage, so retries after a restart still return the original decision.
func (s *Service) operatorIdempotencyReplay(tx ports.CreditTx, key string, req domain.WithdrawalRequest, actor string, actions ...string) (bool, error) {
	event, found, err := tx.FindWithdrawalEventByIdempotencyKey(key)
	if err != nil || !found {
		return false, err
	}
	if event.RequestID != req.ID || event.ActorKind != "operator" || event.Actor != strings.TrimSpace(actor) {
		return false, ports.ErrConflict
	}
	for _, action := range actions {
		if event.Action == action {
			return true, nil
		}
	}
	return false, ports.ErrConflict
}

// ApproveWithdrawal fixes the calculated amount and keeps the hold. It never calls the
// provider and never cancels credits; only a provider-confirmed result does that.
func (s *Service) ApproveWithdrawal(ctx context.Context, in WithdrawalDecisionInput) (domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if in.UserID == "" || in.RequestID == "" {
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	if err := withdrawalRequestAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	now := s.now()
	var out domain.WithdrawalRequest
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		req, err := tx.GetWithdrawalRequest(in.RequestID)
		if err != nil {
			return err
		}
		purchase, err := tx.GetPurchase(req.PurchaseID)
		if err != nil {
			return err
		}
		if !s.modeVisible(purchase) {
			return ports.ErrNotFound
		}
		if replay, err := s.operatorIdempotencyReplay(tx, in.IdempotencyKey, req, in.Actor, "approved", "closed_no_refund", "approved_noop"); err != nil {
			return err
		} else if replay {
			out = req
			return nil
		}
		if req.Status == domain.WithdrawalApproved || req.Status == domain.WithdrawalRefunded {
			// A successful no-op decision still consumes its idempotency key so it cannot be
			// reused on another request/action.
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
				Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "approved_noop",
				Reason:         "already " + string(req.Status) + ": " + strings.TrimSpace(in.Reason),
				IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
			}); err != nil {
				return err
			}
			out = req
			return nil
		}
		if !req.Status.Active() {
			return ports.ErrWithdrawalState
		}
		switch purchase.Status {
		case domain.PurchaseNeedsReview, domain.PurchaseChargebackOpen, domain.PurchaseChargebackLost,
			domain.PurchaseRefunded:
			return ports.ErrWithdrawalBlocked
		}
		lot, ok, err := tx.FindLotByPurchaseID(purchase.ID)
		if err != nil {
			return err
		}
		if !ok {
			return ports.ErrWithdrawalBlocked
		}
		reservations, err := tx.ListReservations(in.UserID)
		if err != nil {
			return err
		}
		for _, reservation := range reservations {
			if reservation.LotID == lot.ID && reservation.State == domain.ReservationReserved {
				return ports.ErrWithdrawalBlocked
			}
		}
		if err := s.expireDueTx(ctx, tx, in.UserID, now, "system", "lot expired"); err != nil {
			return err
		}
		entries, err := tx.ListLedger(in.UserID)
		if err != nil {
			return err
		}
		var available, consumed, expired int
		for _, entry := range entries {
			if entry.LotID != lot.ID {
				continue
			}
			switch entry.Kind {
			case domain.CreditConsume:
				consumed += entry.Credits
			case domain.CreditExpire:
				expired += entry.Credits
			}
		}
		available = rawAvailable(entriesByLot(entries)[lot.ID])
		if available < 0 {
			available = 0
		}
		gross := purchase.PriceMinor
		if purchase.AmountTotalMinor != nil && *purchase.AmountTotalMinor > 0 {
			gross = *purchase.AmountTotalMinor
		}
		remaining := gross - purchase.RefundedAmountMinor
		if remaining < 0 {
			remaining = 0
		}
		amount := withdrawalAmount(gross, available, lot.CreditsGranted, remaining)
		req.PolicyVersion = s.Withdrawals.PolicyVersion
		req.TermsVersion = s.Withdrawals.TermsVersion
		req.CalculationVersion = s.Withdrawals.CalculationVersion
		req.GrantedCredits = lot.CreditsGranted
		req.UnusedCredits = available
		req.ConsumedCredits = consumed
		req.ExpiredCredits = expired
		req.CapturedGrossMinor = gross
		req.PriorRefundedMinor = purchase.RefundedAmountMinor
		req.RefundAmountMinor = amount
		req.LastActor = strings.TrimSpace(in.Actor)
		req.LastReason = strings.TrimSpace(in.Reason)
		req.UpdatedAt = now
		action := "approved"
		if amount == 0 {
			req.Status = domain.WithdrawalClosedNoRefund
			req.ClosedAt = &now
			req.LastReason = "no refundable unused credits: " + strings.TrimSpace(in.Reason)
			action = "closed_no_refund"
		} else {
			req.Status = domain.WithdrawalApproved
			req.ApprovedAt = &now
		}
		if err := tx.UpdateWithdrawalRequest(req); err != nil {
			return err
		}
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
			Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: action,
			Reason: req.LastReason, IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
		}); err != nil {
			return err
		}
		out = req
		return nil
	})
	return out, err
}

// RejectWithdrawal closes an active request and releases its hold without any provider
// call or credit cancellation. It also closes a failed/abandoned approved request.
func (s *Service) RejectWithdrawal(ctx context.Context, in WithdrawalDecisionInput) (domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if in.UserID == "" || in.RequestID == "" {
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	if err := withdrawalRequestAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	now := s.now()
	var out domain.WithdrawalRequest
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		req, err := tx.GetWithdrawalRequest(in.RequestID)
		if err != nil {
			return err
		}
		purchase, err := tx.GetPurchase(req.PurchaseID)
		if err != nil {
			return err
		}
		if !s.modeVisible(purchase) {
			return ports.ErrNotFound
		}
		if replay, err := s.operatorIdempotencyReplay(tx, in.IdempotencyKey, req, in.Actor, "rejected", "rejected_noop"); err != nil {
			return err
		} else if replay {
			out = req
			return nil
		}
		if req.Status == domain.WithdrawalRejected {
			// A successful no-op reject likewise consumes its idempotency key.
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
				Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "rejected_noop",
				Reason:         "already rejected: " + strings.TrimSpace(in.Reason),
				IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
			}); err != nil {
				return err
			}
			out = req
			return nil
		}
		if req.Status == domain.WithdrawalRefunded || req.Status == domain.WithdrawalClosedNoRefund {
			return ports.ErrWithdrawalState
		}
		// An approved request may not be abandoned while a provider refund is pending or
		// confirmed: a later provider success must still be able to cancel unused credits.
		records, err := tx.ListProviderRefundRecords(in.UserID)
		if err != nil {
			return err
		}
		for _, record := range records {
			if record.RequestID == req.ID && (record.Status == "pending" || record.Status == "succeeded") {
				return ports.ErrWithdrawalBlocked
			}
		}
		req.Status = domain.WithdrawalRejected
		req.ClosedAt = &now
		req.LastActor = strings.TrimSpace(in.Actor)
		req.LastReason = strings.TrimSpace(in.Reason)
		req.UpdatedAt = now
		if err := tx.UpdateWithdrawalRequest(req); err != nil {
			return err
		}
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
			Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "rejected",
			Reason: req.LastReason, IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
		}); err != nil {
			return err
		}
		out = req
		return nil
	})
	return out, err
}

// RecordProviderRefund records a provider refund result. A succeeded result cancels the
// request's unused credits through one idempotent append-only refund entry; a failed or
// pending result keeps the hold. No provider call is made by this method; ExecuteWithdrawalRefund
// and signed provider events feed it.
func (s *Service) RecordProviderRefund(ctx context.Context, in ProviderRefundInput) (domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if in.UserID == "" || in.RequestID == "" || strings.TrimSpace(in.ProviderRefundID) == "" {
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	if in.AmountMinor <= 0 || strings.TrimSpace(in.Currency) == "" {
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	switch in.Status {
	case "pending", "succeeded", "failed", "canceled":
	default:
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	if err := withdrawalRequestAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	now := s.now()
	var out domain.WithdrawalRequest
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		req, err := s.recordProviderRefundTx(ctx, tx, in, now)
		if err != nil {
			return err
		}
		out = req
		return nil
	})
	return out, err
}

// recordProviderRefundTx is the transaction-scoped provider-result recorder shared by the
// explicit execution action, the public recording seam and signed refund events. It
// enforces the active mode, the approved amount/currency and idempotent provider ids.
func (s *Service) recordProviderRefundTx(ctx context.Context, tx ports.CreditTx, in ProviderRefundInput, now time.Time) (domain.WithdrawalRequest, error) {
	req, err := tx.GetWithdrawalRequest(in.RequestID)
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	purchase, err := tx.GetPurchase(req.PurchaseID)
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if !s.modeVisible(purchase) {
		return domain.WithdrawalRequest{}, ports.ErrNotFound
	}
	if req.Status != domain.WithdrawalApproved && req.Status != domain.WithdrawalRefunded {
		return domain.WithdrawalRequest{}, ports.ErrWithdrawalState
	}
	if in.AmountMinor != req.RefundAmountMinor || strings.ToUpper(strings.TrimSpace(in.Currency)) != req.Currency {
		return domain.WithdrawalRequest{}, ports.ErrConflict
	}
	existing, found, err := tx.FindProviderRefundByProviderID(strings.TrimSpace(in.ProviderRefundID))
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if found {
		if existing.RequestID != req.ID || existing.AmountMinor != in.AmountMinor ||
			existing.Currency != req.Currency || existing.UserID != in.UserID {
			return domain.WithdrawalRequest{}, ports.ErrConflict
		}
		if existing.Status == in.Status || (existing.Status == "succeeded" && req.Status == domain.WithdrawalRefunded) {
			return req, nil
		}
		existing.Status = in.Status
		existing.UpdatedAt = now
		if in.ProviderCreatedAt != nil {
			existing.ProviderCreatedAt = in.ProviderCreatedAt
		}
		if err := tx.UpdateProviderRefundRecord(existing); err != nil {
			return domain.WithdrawalRequest{}, err
		}
	} else {
		record := domain.ProviderRefundRecord{
			ID: domain.NewProviderRefundRecordID(), RequestID: req.ID, PurchaseID: req.PurchaseID,
			UserID: in.UserID, Provider: "stripe", ProviderRefundID: strings.TrimSpace(in.ProviderRefundID),
			AmountMinor: in.AmountMinor, Currency: req.Currency, Status: in.Status,
			ProviderCreatedAt: in.ProviderCreatedAt, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.InsertProviderRefundRecord(record); err != nil {
			return domain.WithdrawalRequest{}, err
		}
	}
	if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
		ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
		Actor: strings.TrimSpace(in.Actor), ActorKind: actorKindFor(in.Actor), Action: "provider_refund_recorded",
		Reason: "provider status " + in.Status + ": " + strings.TrimSpace(in.Reason), CreatedAt: now,
	}); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if in.Status == "succeeded" && req.Status == domain.WithdrawalApproved {
		lot, ok, err := tx.FindLotByPurchaseID(req.PurchaseID)
		if err != nil {
			return domain.WithdrawalRequest{}, err
		}
		if ok {
			if err := s.expireDueTx(ctx, tx, in.UserID, now, "system", "lot expired"); err != nil {
				return domain.WithdrawalRequest{}, err
			}
			entries, err := tx.ListLedger(in.UserID)
			if err != nil {
				return domain.WithdrawalRequest{}, err
			}
			available := rawAvailable(entriesByLot(entries)[lot.ID])
			if available < 0 {
				available = 0
			}
			cancel := req.UnusedCredits
			if cancel > available {
				cancel = available
			}
			key := "withdrawal_refund:" + string(req.ID)
			if cancel > 0 {
				if _, exists, err := tx.FindLedgerByIdempotencyKey(key); err != nil {
					return domain.WithdrawalRequest{}, err
				} else if !exists {
					entry := domain.CreditLedgerEntry{
						ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: lot.ID,
						PurchaseID: &req.PurchaseID, Kind: domain.CreditRefund, Credits: cancel,
						Actor:          strings.TrimSpace(in.Actor),
						Reason:         "withdrawal refund confirmed: " + strings.TrimSpace(in.Reason),
						IdempotencyKey: key, CreatedAt: now,
					}
					if err := tx.InsertLedger(entry); err != nil {
						return domain.WithdrawalRequest{}, err
					}
				}
			}
		}
		req.Status = domain.WithdrawalRefunded
		req.ClosedAt = &now
		req.LastActor = strings.TrimSpace(in.Actor)
		req.LastReason = strings.TrimSpace(in.Reason)
		req.UpdatedAt = now
		if err := tx.UpdateWithdrawalRequest(req); err != nil {
			return domain.WithdrawalRequest{}, err
		}
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: in.UserID,
			Actor: strings.TrimSpace(in.Actor), ActorKind: actorKindFor(in.Actor), Action: "refunded",
			Reason: strings.TrimSpace(in.Reason), CreatedAt: now,
		}); err != nil {
			return domain.WithdrawalRequest{}, err
		}
	}
	return req, nil
}

func withdrawalPurchaseBlocksRefund(p domain.Purchase) bool {
	switch p.Status {
	case domain.PurchaseNeedsReview, domain.PurchaseChargebackOpen,
		domain.PurchaseChargebackLost, domain.PurchaseRefunded:
		return true
	}
	return false
}

// ExecuteWithdrawalRefund is the explicit, separate operator action that creates the
// provider refund for an APPROVED request. Approval fixed the amount and hold; this method
// rechecks the request, purchase and mode, calls the stored PaymentIntent through the
// refunder port, and records the provider result. Only a provider-confirmed succeeded
// result cancels unused credits (through the same idempotent ledger path as a recorded
// provider result). A pending/failed result keeps the hold so the operator can retry with
// a new explicit action or abandon/reject the request. No automatic refund path exists.
func (s *Service) ExecuteWithdrawalRefund(ctx context.Context, in WithdrawalRefundInput) (domain.WithdrawalRequest, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if in.UserID == "" || in.RequestID == "" {
		return domain.WithdrawalRequest{}, ports.ErrInvalidInput
	}
	if err := withdrawalRequestAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if !in.Confirm {
		return domain.WithdrawalRequest{}, ports.ErrWithdrawalConfirm
	}
	if s.Refunder == nil {
		return domain.WithdrawalRequest{}, ports.ErrPaymentsUnavailable
	}
	var (
		req      domain.WithdrawalRequest
		purchase domain.Purchase
		replay   bool
	)
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		current, err := tx.GetWithdrawalRequest(in.RequestID)
		if err != nil {
			return err
		}
		p, err := tx.GetPurchase(current.PurchaseID)
		if err != nil {
			return err
		}
		if !s.modeVisible(p) {
			return ports.ErrNotFound
		}
		if foundReplay, err := s.operatorIdempotencyReplay(tx, in.IdempotencyKey, current, in.Actor, "refund_executed"); err != nil {
			return err
		} else if foundReplay {
			req, purchase, replay = current, p, true
			return nil
		}
		if current.Status != domain.WithdrawalApproved {
			return ports.ErrWithdrawalState
		}
		if withdrawalPurchaseBlocksRefund(p) {
			return ports.ErrWithdrawalBlocked
		}
		if strings.TrimSpace(p.StripePaymentIntentID) == "" {
			return ports.ErrWithdrawalBlocked
		}
		if current.RefundAmountMinor <= 0 || strings.TrimSpace(current.Currency) == "" {
			return ports.ErrWithdrawalState
		}
		// A local provider success should already have settled the request. If it has
		// not, stop rather than creating a second provider refund.
		records, err := tx.ListProviderRefundRecords(in.UserID)
		if err != nil {
			return err
		}
		for _, record := range records {
			if record.RequestID == current.ID && record.Status == "succeeded" {
				return ports.ErrWithdrawalState
			}
		}
		req, purchase = current, p
		return nil
	})
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if replay {
		return req, nil
	}
	result, err := s.Refunder.CreatePackRefund(ctx, domain.PackRefundInput{
		Purchase: purchase, WithdrawalRequestID: req.ID,
		AmountMinor: req.RefundAmountMinor, Currency: req.Currency,
	})
	if err != nil {
		s.auditRefundExecutionFailure(ctx, in, err)
		return domain.WithdrawalRequest{}, fmt.Errorf("withdrawals: execute provider refund: %w", err)
	}
	now := s.now()
	var out domain.WithdrawalRequest
	err = s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		current, err := tx.GetWithdrawalRequest(in.RequestID)
		if err != nil {
			return err
		}
		p, err := tx.GetPurchase(current.PurchaseID)
		if err != nil {
			return err
		}
		if !s.modeVisible(p) {
			return ports.ErrNotFound
		}
		if foundReplay, err := s.operatorIdempotencyReplay(tx, in.IdempotencyKey, current, in.Actor, "refund_executed"); err != nil {
			return err
		} else if foundReplay {
			out = current
			return nil
		}
		if current.Status != domain.WithdrawalApproved {
			return ports.ErrWithdrawalState
		}
		if withdrawalPurchaseBlocksRefund(p) {
			return ports.ErrWithdrawalBlocked
		}
		updated, err := s.recordProviderRefundTx(ctx, tx, ProviderRefundInput{
			UserID: in.UserID, RequestID: current.ID, ProviderRefundID: result.RefundID,
			AmountMinor: result.AmountMinor, Currency: result.Currency, Status: result.Status,
			ProviderCreatedAt: result.CreatedAt, Actor: strings.TrimSpace(in.Actor),
			Reason:         "explicit operator refund execution: " + strings.TrimSpace(in.Reason),
			IdempotencyKey: in.IdempotencyKey,
		}, now)
		if err != nil {
			return err
		}
		if result.Status == "succeeded" {
			// A success consumes the operator key durably. Pending/failed results keep the
			// request approved and allow an explicit retry to call the provider again with
			// the same request-derived provider idempotency key.
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
				Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_executed",
				Reason:         "provider refund succeeded: " + strings.TrimSpace(in.Reason),
				IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		out = updated
		return nil
	})
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	return out, nil
}

func (s *Service) auditRefundExecutionFailure(ctx context.Context, in WithdrawalRefundInput, cause error) {
	// The failure is audited without consuming the operator key (the event key stays
	// empty); the provider call itself remains idempotent by the request-derived key.
	_ = s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		current, err := tx.GetWithdrawalRequest(in.RequestID)
		if err != nil || current.UserID != in.UserID {
			return nil
		}
		return tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
			Actor: strings.TrimSpace(in.Actor), ActorKind: "operator",
			Action: "refund_execution_failed",
			Reason: "provider refund request failed: " + cause.Error(), CreatedAt: s.now(),
		})
	})
}

func actorKindFor(actor string) string {
	if actor == "system" || actor == "stripe" {
		return "system"
	}
	return "operator"
}

func activeWithdrawalPurchases(reqs []domain.WithdrawalRequest) map[domain.PurchaseID]bool {
	held := map[domain.PurchaseID]bool{}
	for _, req := range reqs {
		if req.Status.Active() {
			held[req.PurchaseID] = true
		}
	}
	return held
}

// withdrawalHeld reports the held credits for a purchase by summing the purchase's
// ledger-derived available credits while a request is active.
func withdrawalHeld(lot domain.CreditLot, held map[domain.PurchaseID]bool, available int) int {
	if lot.PurchaseID == nil || !held[*lot.PurchaseID] || available <= 0 {
		return 0
	}
	return available
}
