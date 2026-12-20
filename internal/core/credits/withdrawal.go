package credits

import (
	"context"
	"errors"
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
	AttemptID         domain.WithdrawalRefundAttemptID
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
		if s.Withdrawals.Temporary {
			// Durable marker for the temporary owner-authorized path. It is an audit event
			// instead of a schema change, and the final gate never writes it.
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: request.ID, UserID: in.userID,
				Actor: "system", ActorKind: "system", Action: "temporary_owner_authorization",
				Reason: "temporary owner-authorized withdrawal; counsel_reviewed:false", CreatedAt: now,
			}); err != nil {
				return err
			}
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

// WithdrawalRefundAttempts returns the owner-scoped durable provider refund attempts for
// operator inspection. It is read-only and never calls the provider.
func (s *Service) WithdrawalRefundAttempts(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRefundAttempt, error) {
	if err := s.requireWithdrawalGate(); err != nil {
		return nil, err
	}
	var out []domain.WithdrawalRefundAttempt
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		attempts, err := tx.ListWithdrawalRefundAttempts(userID)
		if err != nil {
			return err
		}
		visible, err := s.visibleWithdrawalIDs(tx, userID)
		if err != nil {
			return err
		}
		for _, attempt := range attempts {
			if visible[attempt.RequestID] {
				out = append(out, attempt)
			}
		}
		return nil
	})
	return out, err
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
		// An approved request may not be abandoned while a provider refund is in flight,
		// ambiguous (API timeout), pending, or confirmed: a later provider success must still
		// be able to settle the request and cancel unused credits.
		attempts, err := tx.ListWithdrawalRefundAttempts(in.UserID)
		if err != nil {
			return err
		}
		for _, attempt := range attempts {
			if attempt.RequestID == req.ID && attempt.State.BlocksRelease() {
				return ports.ErrWithdrawalBlocked
			}
		}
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

func refundAttemptStateForStatus(status string) domain.WithdrawalRefundAttemptState {
	switch status {
	case "pending":
		return domain.RefundAttemptSubmitted
	case "succeeded":
		return domain.RefundAttemptSucceeded
	case "failed":
		return domain.RefundAttemptFailed
	case "canceled":
		return domain.RefundAttemptCanceled
	}
	return ""
}

// updateRefundAttemptTx applies a provider refund status to the durable attempt named by
// ProviderRefundInput.AttemptID. The attempt is optional for the legacy/manual recording
// seam, but explicit execution and signed refund events pass it. A provider success always
// marks the attempt succeeded (it is the money fact); once a provider-confirmed
// failed/canceled attempt is terminal, a later pending/failed event cannot resurrect it.
func (s *Service) updateRefundAttemptTx(tx ports.CreditTx, in ProviderRefundInput, now time.Time) error {
	if in.AttemptID == "" {
		return nil
	}
	attempts, err := tx.ListWithdrawalRefundAttempts(in.UserID)
	if err != nil {
		return err
	}
	next := refundAttemptStateForStatus(in.Status)
	if next == "" {
		return nil
	}
	for i := range attempts {
		attempt := &attempts[i]
		if attempt.ID != in.AttemptID {
			continue
		}
		if attempt.UserID != in.UserID || attempt.RequestID != in.RequestID {
			return ports.ErrConflict
		}
		switch {
		case next == domain.RefundAttemptSucceeded:
			attempt.State = domain.RefundAttemptSucceeded
		case attempt.State == domain.RefundAttemptInProgress || attempt.State == domain.RefundAttemptSubmitted:
			attempt.State = next
		case attempt.State == domain.RefundAttemptSucceeded:
			// Already terminal success; never downgrade.
		default:
			// A provider-confirmed failed/canceled attempt is terminal. A late pending
			// event for the same attempt does not reopen it.
		}
		if strings.TrimSpace(in.ProviderRefundID) != "" {
			attempt.ProviderRefundID = strings.TrimSpace(in.ProviderRefundID)
		}
		attempt.UpdatedAt = now
		return tx.UpdateWithdrawalRefundAttempt(*attempt)
	}
	return nil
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
	if err := s.updateRefundAttemptTx(tx, in, now); err != nil {
		return domain.WithdrawalRequest{}, err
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
		if !providerRefundRowTransitionAllowed(existing.Status, in.Status) {
			// Terminal provider rows are sticky: a late out-of-order pending event for a
			// failed/canceled refund must not reopen the row or block release, and a
			// succeeded row is never downgraded. Only an unreported success may correct a
			// terminal failure; all other status changes stay on the terminal result.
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

func providerRefundIdempotencyKey(requestID domain.WithdrawalRequestID, attemptNumber int) string {
	if attemptNumber <= 1 {
		return "pack-refund:" + string(requestID)
	}
	return fmt.Sprintf("pack-refund:%s:%d", requestID, attemptNumber)
}

func latestRefundAttempt(attempts []domain.WithdrawalRefundAttempt, requestID domain.WithdrawalRequestID) (domain.WithdrawalRefundAttempt, bool) {
	var latest domain.WithdrawalRefundAttempt
	found := false
	for _, attempt := range attempts {
		if attempt.RequestID != requestID {
			continue
		}
		if !found || attempt.AttemptNumber > latest.AttemptNumber {
			latest, found = attempt, true
		}
	}
	return latest, found
}

func findRefundAttempt(attempts []domain.WithdrawalRefundAttempt, id domain.WithdrawalRefundAttemptID) (domain.WithdrawalRefundAttempt, bool) {
	for _, attempt := range attempts {
		if attempt.ID == id {
			return attempt, true
		}
	}
	return domain.WithdrawalRefundAttempt{}, false
}

func refundAttemptByOperatorKey(attempts []domain.WithdrawalRefundAttempt, key string) (domain.WithdrawalRefundAttempt, bool) {
	if strings.TrimSpace(key) == "" {
		return domain.WithdrawalRefundAttempt{}, false
	}
	for _, attempt := range attempts {
		if attempt.OperatorIdempotencyKey == key {
			return attempt, true
		}
	}
	return domain.WithdrawalRefundAttempt{}, false
}

// ExecuteWithdrawalRefund is the explicit, separate operator action that creates the
// provider refund for an APPROVED request. Approval fixed the amount and hold; this method
// rechecks the request, purchase and mode, calls the stored PaymentIntent through the
// refunder port, and records the provider result. Only a provider-confirmed succeeded
// result cancels unused credits (through the same idempotent ledger path as a recorded
// provider result). No automatic refund path exists.
//
// The durable attempt row is committed under the user lock before the provider call. The
// provider call itself runs while the same user lock is held, so a concurrent dispute or
// needs_review change cannot slip in after the pre-check, and an in-flight/ambiguous call
// blocks rejection/abandonment until a provider result (or a signed event) resolves it.
// This is intentionally a bounded transaction (the CLI enforces the 30s command timeout):
// the runbook requires Postgres statement_timeout and idle_in_transaction_session_timeout
// to be disabled or above that timeout; the local store's in-process lock is bounded by
// the same call. A retry of an uncertain attempt reuses its attempt and provider
// idempotency key; only a terminal failed/canceled attempt permits a new attempt with a
// new key, and each new attempt requires a new operator idempotency key.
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
		attempt       domain.WithdrawalRefundAttempt
		out           domain.WithdrawalRequest
		replay        bool
		reusedAttempt bool
	)
	// Phase 1: validate and durably reserve/reuse the attempt before any provider call.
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
			out, replay = current, true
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
		records, err := tx.ListProviderRefundRecords(in.UserID)
		if err != nil {
			return err
		}
		attempts, err := tx.ListWithdrawalRefundAttempts(in.UserID)
		if err != nil {
			return err
		}
		latest, hasLatest := latestRefundAttempt(attempts, current.ID)
		reuseAttempt := false
		if keyed, foundKey := refundAttemptByOperatorKey(attempts, in.IdempotencyKey); foundKey {
			if keyed.RequestID != current.ID || keyed.UserID != in.UserID || keyed.Actor != strings.TrimSpace(in.Actor) {
				return ports.ErrConflict
			}
			if !hasLatest || latest.ID != keyed.ID {
				// The key belongs to an earlier attempt that has since been superseded; it is
				// not a valid retry key for the newer attempt.
				return ports.ErrConflict
			}
			switch keyed.State {
			case domain.RefundAttemptInProgress, domain.RefundAttemptSubmitted:
				attempt, reuseAttempt, reusedAttempt = keyed, true, true
			case domain.RefundAttemptFailed, domain.RefundAttemptCanceled:
				// Repeating the same operator key replays the terminal attempt outcome; it
				// never starts a second provider attempt. A new explicit attempt requires a
				// new operator idempotency key.
				out, replay = current, true
				return nil
			case domain.RefundAttemptSucceeded:
				if current.Status != domain.WithdrawalRefunded {
					return ports.ErrWithdrawalState
				}
				out, replay = current, true
				return nil
			}
		}
		if hasLatest {
			switch latest.State {
			case domain.RefundAttemptSucceeded:
				return ports.ErrWithdrawalState
			case domain.RefundAttemptInProgress, domain.RefundAttemptSubmitted:
				if latest.OperatorIdempotencyKey != "" && latest.OperatorIdempotencyKey != strings.TrimSpace(in.IdempotencyKey) {
					// Uncertain retries reuse the same attempt and provider key; a new
					// operator key would otherwise be unrecorded if this retry later failed.
					return ports.ErrConflict
				}
				attempt, reuseAttempt, reusedAttempt = latest, true, true
			}
		}
		for _, record := range records {
			if record.RequestID != current.ID {
				continue
			}
			if record.Status == "succeeded" {
				return ports.ErrWithdrawalState
			}
			if record.Status == "pending" && !reuseAttempt {
				// A provider-pending refund without an active local attempt cannot be
				// safely retried with a fresh key.
				return ports.ErrWithdrawalState
			}
		}
		if reuseAttempt {
			return nil
		}
		attemptNumber := 1
		if hasLatest {
			attemptNumber = latest.AttemptNumber + 1
		}
		now := s.now()
		attempt = domain.WithdrawalRefundAttempt{
			ID: domain.NewWithdrawalRefundAttemptID(), RequestID: current.ID, PurchaseID: p.ID,
			UserID: in.UserID, AttemptNumber: attemptNumber,
			ProviderIdempotencyKey: providerRefundIdempotencyKey(current.ID, attemptNumber),
			OperatorIdempotencyKey: strings.TrimSpace(in.IdempotencyKey),
			State:                  domain.RefundAttemptInProgress,
			Actor:                  strings.TrimSpace(in.Actor), Reason: strings.TrimSpace(in.Reason),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.InsertWithdrawalRefundAttempt(attempt); err != nil {
			return err
		}
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
			Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_attempt_started",
			Reason: fmt.Sprintf("provider refund attempt %d started", attemptNumber), CreatedAt: now,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return domain.WithdrawalRequest{}, err
	}
	if replay {
		return out, nil
	}

	// Phase 2: recheck under the same user lock, call the provider while holding it, and
	// record the result in the same transaction. Provider/API errors are committed as an
	// unresolved in-progress attempt so the hold cannot be released while money may move.
	var postErr error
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
			out, replay = current, true
			return nil
		}
		if current.Status != domain.WithdrawalApproved {
			return ports.ErrWithdrawalState
		}
		attempts, err := tx.ListWithdrawalRefundAttempts(in.UserID)
		if err != nil {
			return err
		}
		attempt, found := findRefundAttempt(attempts, attempt.ID)
		if !found {
			return ports.ErrWithdrawalState
		}
		if attempt.State != domain.RefundAttemptInProgress && attempt.State != domain.RefundAttemptSubmitted {
			return ports.ErrWithdrawalState
		}
		now := s.now()
		failBeforeCall := func(reason string, cause error) error {
			attempt.State = domain.RefundAttemptFailed
			attempt.Reason = reason
			attempt.UpdatedAt = now
			if err := tx.UpdateWithdrawalRefundAttempt(attempt); err != nil {
				return err
			}
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
				Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_attempt_failed",
				Reason: reason, CreatedAt: now,
			}); err != nil {
				return err
			}
			postErr = cause
			return nil
		}
		if withdrawalPurchaseBlocksRefund(p) || strings.TrimSpace(p.StripePaymentIntentID) == "" {
			if reusedAttempt {
				// This attempt may already have had a provider call (in flight or an earlier
				// ambiguous timeout). A pre-call block on a retry cannot prove no refund exists
				// on that earlier call, so retain the in-progress/submitted attempt.
				attempt.Reason = "purchase state blocked a retry of an unresolved provider attempt; attempt retained"
				attempt.UpdatedAt = now
				if err := tx.UpdateWithdrawalRefundAttempt(attempt); err != nil {
					return err
				}
				if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
					ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
					Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_attempt_blocked",
					Reason: attempt.Reason, CreatedAt: now,
				}); err != nil {
					return err
				}
				postErr = ports.ErrWithdrawalBlocked
				return nil
			}
			return failBeforeCall("purchase state blocked the provider refund before the call", ports.ErrWithdrawalBlocked)
		}
		result, callErr := s.Refunder.CreatePackRefund(ctx, domain.PackRefundInput{
			Purchase: p, WithdrawalRequestID: current.ID, AttemptID: attempt.ID,
			ProviderIdempotencyKey: attempt.ProviderIdempotencyKey,
			AmountMinor:            current.RefundAmountMinor, Currency: current.Currency,
		})
		if callErr != nil {
			if errors.Is(callErr, ports.ErrRefundNotSubmitted) {
				if reusedAttempt {
					// This retry did not send a create call, but the reused attempt may have
					// had an earlier timed-out/5xx call for the same provider key. A 4xx on a
					// same-key retry can also mean the original is still processing. Keep the
					// attempt unresolved; only a later provider result may settle or fail it.
					attempt.Reason = "provider refund retry not submitted; prior provider attempt retained: " + callErr.Error()
					attempt.UpdatedAt = now
					if err := tx.UpdateWithdrawalRefundAttempt(attempt); err != nil {
						return err
					}
					if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
						ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
						Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_execution_failed",
						Reason: attempt.Reason, CreatedAt: now,
					}); err != nil {
						return err
					}
					postErr = callErr
					return nil
				}
				// Definitive pre-create validation/permission failure on a fresh attempt: no
				// provider refund create call was sent. Mark the attempt terminal failed so a
				// corrected explicit attempt or rejection/abandonment is possible.
				attempt.State = domain.RefundAttemptFailed
				attempt.Reason = "provider refund not submitted: " + callErr.Error()
				attempt.UpdatedAt = now
				if err := tx.UpdateWithdrawalRefundAttempt(attempt); err != nil {
					return err
				}
				if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
					ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
					Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_attempt_failed",
					Reason: attempt.Reason, CreatedAt: now,
				}); err != nil {
					return err
				}
				postErr = callErr
				return nil
			}
			// The provider call may have succeeded even though the response was lost.
			// Keep the durable attempt in progress (or submitted) so RejectWithdrawal
			// blocks and a later signed success can still settle the request.
			attempt.Reason = "provider call uncertain (attempt retained): " + callErr.Error()
			attempt.UpdatedAt = s.now()
			if err := tx.UpdateWithdrawalRefundAttempt(attempt); err != nil {
				return err
			}
			if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
				ID: domain.NewWithdrawalRequestEventID(), RequestID: current.ID, UserID: in.UserID,
				Actor: strings.TrimSpace(in.Actor), ActorKind: "operator", Action: "refund_execution_failed",
				Reason: "provider refund request failed: " + callErr.Error(), CreatedAt: s.now(),
			}); err != nil {
				return err
			}
			postErr = callErr
			return nil
		}
		updated, err := s.recordProviderRefundTx(ctx, tx, ProviderRefundInput{
			UserID: in.UserID, RequestID: current.ID, AttemptID: attempt.ID,
			ProviderRefundID: result.RefundID, AmountMinor: result.AmountMinor, Currency: result.Currency,
			Status: result.Status, ProviderCreatedAt: result.CreatedAt, Actor: strings.TrimSpace(in.Actor),
			Reason:         "explicit operator refund execution: " + strings.TrimSpace(in.Reason),
			IdempotencyKey: in.IdempotencyKey,
		}, now)
		if err != nil {
			return err
		}
		if result.Status == "succeeded" {
			// A success consumes the operator key durably. Pending/failed results keep the
			// request approved; a failed/canceled attempt is terminal and an explicit retry
			// starts a new attempt/provider key, while uncertain retries reuse this attempt.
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
	if replay {
		return out, nil
	}
	if postErr != nil {
		return domain.WithdrawalRequest{}, fmt.Errorf("withdrawals: execute provider refund: %w", postErr)
	}
	return out, nil
}

// providerRefundRowTransitionAllowed encodes the provider refund row's terminal status
// rules. pending may move to any provider result. succeeded is final. failed/canceled are
// final against a late pending/canceled/failed event (Stripe webhooks are not ordered);
// only a provider-confirmed success may prevail over a terminal failure.
func providerRefundRowTransitionAllowed(existing, next string) bool {
	if existing == next {
		return false
	}
	switch existing {
	case "succeeded":
		return false
	case "failed", "canceled":
		return next == "succeeded"
	default:
		return true
	}
}

// SelectProviderRefund chooses one deterministic provider refund row for a request. A
// confirmed success always wins (a later/earlier row update cannot hide it); a pending
// row wins over a terminal failure because an attempt is still in flight; otherwise the
// most recently updated failed/canceled row wins, with provider refund id as tie-breaker.
// The same rule drives the owner provider_refund_status and the operator CLI output.
func SelectProviderRefund(refunds []domain.ProviderRefundRecord, requestID domain.WithdrawalRequestID) (domain.ProviderRefundRecord, bool) {
	rank := func(status string) int {
		switch status {
		case "succeeded":
			return 3
		case "pending":
			return 2
		case "failed", "canceled":
			return 1
		}
		return 0
	}
	var best domain.ProviderRefundRecord
	found := false
	for _, refund := range refunds {
		if refund.RequestID != requestID {
			continue
		}
		if !found || rank(refund.Status) > rank(best.Status) ||
			(rank(refund.Status) == rank(best.Status) &&
				(refund.UpdatedAt.After(best.UpdatedAt) ||
					(refund.UpdatedAt.Equal(best.UpdatedAt) && refund.ProviderRefundID > best.ProviderRefundID))) {
			best, found = refund, true
		}
	}
	return best, found
}

// WithdrawalRefundStatus returns the deterministic owner-visible provider refund status
// for a request, or "" when no provider refund row exists.
func WithdrawalRefundStatus(refunds []domain.ProviderRefundRecord, requestID domain.WithdrawalRequestID) string {
	if refund, ok := SelectProviderRefund(refunds, requestID); ok {
		return refund.Status
	}
	return ""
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
