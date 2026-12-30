package credits

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Event type names normalized by the pack adapter. The core never imports Stripe.
const (
	eventCheckoutCompleted    = "checkout.session.completed"
	eventCheckoutAsyncPaid    = "checkout.session.async_payment_succeeded"
	eventCheckoutAsyncFailed  = "checkout.session.async_payment_failed"
	eventCheckoutExpired      = "checkout.session.expired"
	eventChargeRefunded       = "charge.refunded"
	eventChargeDisputeCreated = "charge.dispute.created"
	eventChargeDisputeClosed  = "charge.dispute.closed"
	eventChargeSucceeded      = "charge.succeeded"
	eventRefundCreated        = "refund.created"
	eventRefundUpdated        = "refund.updated"
	eventRefundFailed         = "refund.failed"
)

// HandleWebhook verifies the separate pack endpoint signature and applies zero or one
// normalized event. A bad signature returns ErrWebhookRejected (HTTP 400); replay is
// fenced by processed_stripe_events plus the purchase/lot uniqueness.
func (s *Service) HandleWebhook(ctx context.Context, payload []byte, signature string) error {
	if !s.checkoutEnabled() {
		return ports.ErrPaymentsUnavailable
	}
	ev, ok, err := s.Payments.HandleWebhook(ctx, payload, signature)
	if err != nil {
		return fmt.Errorf("%w", ErrWebhookRejected)
	}
	if !ok {
		return nil
	}
	return s.ApplyPaymentEvent(ctx, ev)
}

// ApplyPaymentEvent applies a normalized signed pack event exactly once.
func (s *Service) ApplyPaymentEvent(ctx context.Context, ev domain.PackPaymentEvent) error {
	if strings.TrimSpace(ev.EventID) == "" {
		return ports.ErrInvalidInput
	}
	purchase, found, err := s.lookupPurchaseForEvent(ctx, ev)
	if err != nil {
		return err
	}
	if !found {
		// A valid event for an unknown purchase is acknowledged without a retry loop.
		return nil
	}
	// An active test/live service never mutates a purchase stamped for the other mode. A
	// valid provider event for the other mode is acknowledged, not retried or regranted.
	if s.Mode.CheckoutEnabled() && purchase.Mode != s.Mode {
		return nil
	}
	now := s.now()
	applied := ""
	err = s.Store.WithUserLock(ctx, purchase.UserID, func(tx ports.CreditTx) error {
		current, err := tx.GetPurchase(purchase.ID)
		if errors.Is(err, ports.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, seen, err := tx.FindStripeEvent(ev.EventID); err != nil {
			return err
		} else if seen {
			return nil
		}
		outcome, err := s.applyEventTx(ctx, tx, &current, ev, now)
		if err != nil {
			return err
		}
		current.UpdatedAt = now
		if err := tx.UpdatePurchase(current); err != nil {
			return err
		}
		if err := tx.InsertStripeEvent(domain.ProcessedStripeEvent{
			EventID: ev.EventID, Type: ev.Type, PurchaseID: &current.ID,
			Outcome: outcome, ProcessedAt: now,
		}); err != nil {
			return err
		}
		applied = outcome
		return nil
	})
	if err != nil {
		return err
	}
	if applied != "" && s.Metrics != nil {
		s.Metrics.Inc("insteadly_payment_events_total", map[string]string{"type": ev.Type, "result": applied})
		// The needs-review gauge is refreshed after every applied event so it reflects
		// the current purchase state without a high-cardinality label.
		if purchases, err := s.Store.ListAllPurchases(ctx); err == nil {
			review := 0
			for _, p := range purchases {
				if p.Status == domain.PurchaseNeedsReview {
					review++
				}
			}
			s.Metrics.Set("insteadly_purchases_needs_review", nil, float64(review))
		}
	}
	return nil
}

func (s *Service) lookupPurchaseForEvent(ctx context.Context, ev domain.PackPaymentEvent) (domain.Purchase, bool, error) {
	if ev.PurchaseID != nil && *ev.PurchaseID != "" {
		p, err := s.Store.GetPurchaseByID(ctx, *ev.PurchaseID)
		if err == nil {
			return p, true, nil
		}
		if !errors.Is(err, ports.ErrNotFound) {
			return domain.Purchase{}, false, err
		}
	}
	if strings.TrimSpace(ev.SessionID) != "" {
		p, err := s.Store.GetPurchaseBySessionID(ctx, ev.SessionID)
		if err == nil {
			return p, true, nil
		}
		if !errors.Is(err, ports.ErrNotFound) {
			return domain.Purchase{}, false, err
		}
	}
	if strings.TrimSpace(ev.PaymentIntentID) != "" {
		p, err := s.Store.GetPurchaseByPaymentIntentID(ctx, ev.PaymentIntentID)
		if err == nil {
			return p, true, nil
		}
		if !errors.Is(err, ports.ErrNotFound) {
			return domain.Purchase{}, false, err
		}
	}
	return domain.Purchase{}, false, nil
}

func copyAmount(dst **int64, src *int64) {
	if src == nil {
		return
	}
	v := *src
	*dst = &v
}

func (s *Service) applyEventTx(ctx context.Context, tx ports.CreditTx, p *domain.Purchase, ev domain.PackPaymentEvent, now time.Time) (string, error) {
	switch ev.Type {
	case eventCheckoutCompleted, eventCheckoutAsyncPaid:
		if ev.PaymentStatus != "paid" {
			if ev.Type == eventCheckoutCompleted {
				return "pending_payment", nil
			}
			return "noop", nil
		}
		return s.applyPaidTx(tx, p, ev, now)
	case eventCheckoutAsyncFailed:
		if p.Status == domain.PurchaseCheckoutPending {
			p.Status = domain.PurchasePaymentFailed
		}
		return "payment_failed", nil
	case eventCheckoutExpired:
		// A late paid event wins over a later expired event; a paid purchase is never
		// moved back to expired.
		if p.Status == domain.PurchaseCheckoutPending || p.Status == domain.PurchasePaymentFailed {
			p.Status = domain.PurchaseExpired
		}
		return "expired", nil
	case eventChargeRefunded:
		return s.applyRefundTx(tx, p, ev, now)
	case eventChargeDisputeCreated:
		p.StripeDisputeID = ev.DisputeID
		p.StripeDisputeStatus = ev.DisputeStatus
		if p.Status != domain.PurchaseChargebackLost {
			p.Status = domain.PurchaseChargebackOpen
		}
		return "chargeback_open", nil
	case eventChargeDisputeClosed:
		p.StripeDisputeID = ev.DisputeID
		p.StripeDisputeStatus = ev.DisputeStatus
		status := strings.ToLower(strings.TrimSpace(ev.DisputeStatus))
		switch status {
		case "lost":
			p.Status = domain.PurchaseChargebackLost
			if err := s.revokeAvailableTx(tx, p, now, "chargeback lost"); err != nil {
				return "", err
			}
			return "chargeback_lost", nil
		case "won":
			p.Status = domain.PurchaseChargebackWon
			return "chargeback_won", nil
		default:
			p.Status = domain.PurchaseChargebackOpen
			return "chargeback_open", nil
		}
	case eventRefundCreated, eventRefundUpdated, eventRefundFailed:
		return s.applyProviderRefundEventTx(ctx, tx, p, ev, now)
	case eventChargeSucceeded:
		// Receipt/tax metadata only; never a second grant.
		copyAmount(&p.AmountSubtotalMinor, ev.AmountSubtotalMinor)
		copyAmount(&p.AmountTaxMinor, ev.AmountTaxMinor)
		copyAmount(&p.AmountTotalMinor, ev.AmountTotalMinor)
		if ev.ReceiptURL != "" {
			p.StripeReceiptURL = ev.ReceiptURL
		}
		if ev.InvoiceID != "" {
			p.StripeInvoiceID = ev.InvoiceID
		}
		if ev.InvoiceURL != "" {
			p.StripeInvoiceURL = ev.InvoiceURL
		}
		if ev.PaymentIntentID != "" && p.StripePaymentIntentID == "" {
			p.StripePaymentIntentID = ev.PaymentIntentID
		}
		return "metadata", nil
	default:
		return "ignored", nil
	}
}

func (s *Service) applyPaidTx(tx ports.CreditTx, p *domain.Purchase, ev domain.PackPaymentEvent, now time.Time) (string, error) {
	// Record money metadata even when the event later proves inconsistent.
	copyAmount(&p.AmountSubtotalMinor, ev.AmountSubtotalMinor)
	copyAmount(&p.AmountTaxMinor, ev.AmountTaxMinor)
	copyAmount(&p.AmountTotalMinor, ev.AmountTotalMinor)
	if ev.ReceiptURL != "" {
		p.StripeReceiptURL = ev.ReceiptURL
	}
	if ev.InvoiceID != "" {
		p.StripeInvoiceID = ev.InvoiceID
	}
	if ev.InvoiceURL != "" {
		p.StripeInvoiceURL = ev.InvoiceURL
	}
	if ev.PaymentIntentID != "" {
		if p.StripePaymentIntentID != "" && p.StripePaymentIntentID != ev.PaymentIntentID {
			p.Status = domain.PurchaseNeedsReview
			return "needs_review", nil
		}
		p.StripePaymentIntentID = ev.PaymentIntentID
	}
	if ev.SessionID != "" {
		if p.StripeCheckoutSessionID != "" && p.StripeCheckoutSessionID != ev.SessionID {
			p.Status = domain.PurchaseNeedsReview
			return "needs_review", nil
		}
		if p.StripeCheckoutSessionID == "" {
			p.StripeCheckoutSessionID = ev.SessionID
		}
	}
	if p.Status == domain.PurchaseNeedsReview {
		return "needs_review", nil
	}
	if p.Status == domain.PurchaseRefunded || p.Status == domain.PurchaseChargebackLost ||
		p.Status == domain.PurchasePartiallyRefunded || p.Status == domain.PurchaseChargebackOpen ||
		p.Status == domain.PurchaseChargebackWon {
		// Money state already advanced; never grant on a refunded/charged-back purchase.
		return "already_paid", nil
	}
	if msg := validatePaidEvent(*p, ev); msg != "" {
		p.Status = domain.PurchaseNeedsReview
		return "needs_review", nil
	}
	paidAt := ev.OccurredAt
	if paidAt.IsZero() {
		paidAt = now
	} else {
		paidAt = paidAt.UTC()
	}
	lot, hasLot, err := tx.FindLotByPurchaseID(p.ID)
	if err != nil {
		return "", err
	}
	if !hasLot {
		if p.MarketID == domain.PromoGlobalMarketID {
			p.Status = domain.PurchaseNeedsReview
			return "needs_review", nil
		}
		expiresAt, err := expiringValidity(paidAt, p.MarketTimezone, p.ValidityMonths)
		if err != nil {
			p.Status = domain.PurchaseNeedsReview
			return "needs_review", nil //nolint:nilerr // malformed stored lot is a review state, not a transient failure
		}
		lot = domain.CreditLot{
			ID: domain.NewCreditLotID(), UserID: p.UserID, PurchaseID: &p.ID,
			Source: domain.CreditLotPurchase, OfferID: p.OfferID, OfferVersion: p.OfferVersion,
			MarketID: p.MarketID, MarketTimezone: p.MarketTimezone,
			CreditsGranted: p.Credits, ExpiresAt: expiresAt, CreatedAt: now,
		}
		if err := tx.InsertLot(lot); err != nil {
			return "", err
		}
	}
	if p.Status != domain.PurchasePaid {
		p.Status = domain.PurchasePaid
		p.PaidAt = &paidAt
	}
	grantKey := "grant:" + string(p.ID)
	if _, ok, err := tx.FindLedgerByIdempotencyKey(grantKey); err != nil {
		return "", err
	} else if !ok {
		entry := domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: p.UserID, LotID: lot.ID,
			PurchaseID: &p.ID, Kind: domain.CreditGrant, Credits: p.Credits,
			Actor: "stripe", Reason: "purchase paid", IdempotencyKey: grantKey, CreatedAt: now,
		}
		if err := tx.InsertLedger(entry); err != nil {
			return "", err
		}
	}
	return "granted", nil
}

// validatePaidEvent enforces the provider paid/currency/positive-amount checks and the
// server snapshot amount. A failure marks needs_review and never grants automatically.
func validatePaidEvent(p domain.Purchase, ev domain.PackPaymentEvent) string {
	if !ev.Paid || strings.TrimSpace(ev.PaymentStatus) != "paid" {
		return "payment_status"
	}
	if strings.TrimSpace(ev.Currency) == "" || strings.ToUpper(ev.Currency) != p.Currency {
		return "currency"
	}
	if ev.AmountTotalMinor == nil || *ev.AmountTotalMinor <= 0 {
		return "amount_total"
	}
	switch p.TaxTreatment {
	case domain.TaxTreatmentInclusive:
		if *ev.AmountTotalMinor != p.PriceMinor {
			return "inclusive_total"
		}
	case domain.TaxTreatmentExclusive:
		if ev.AmountSubtotalMinor == nil || *ev.AmountSubtotalMinor != p.PriceMinor {
			return "exclusive_subtotal"
		}
		if *ev.AmountTotalMinor < p.PriceMinor {
			return "exclusive_total"
		}
	default:
		return "tax_treatment"
	}
	return ""
}

// applyProviderRefundEventTx applies a signed refund.created/updated/failed event to the
// withdrawal request named by the refund metadata. Events without a withdrawal request are
// acknowledged without mutation (an out-of-band dashboard refund is reconciled, not
// silently turned into a withdrawal). The amount and currency must match the approved
// request exactly; a mismatch/unknown request is audited or ignored without cancelling
// credits. Duplicate events are already fenced by processed_stripe_events, and repeated
// provider refund ids update one local financial row idempotently.
func (s *Service) applyProviderRefundEventTx(ctx context.Context, tx ports.CreditTx, p *domain.Purchase, ev domain.PackPaymentEvent, now time.Time) (string, error) {
	if strings.TrimSpace(ev.ProviderRefundID) == "" || ev.ProviderRefundAmountMinor == nil ||
		*ev.ProviderRefundAmountMinor <= 0 || strings.TrimSpace(ev.Currency) == "" {
		return "refund_ignored", nil
	}
	switch ev.ProviderRefundStatus {
	case "pending", "succeeded", "failed", "canceled":
	default:
		return "refund_ignored", nil
	}
	if ev.WithdrawalRequestID == nil || *ev.WithdrawalRequestID == "" {
		return "refund_no_request", nil
	}
	req, err := tx.GetWithdrawalRequest(*ev.WithdrawalRequestID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return "refund_unknown_request", nil
		}
		return "", err
	}
	if req.UserID != p.UserID || req.PurchaseID != p.ID {
		return "refund_request_mismatch", nil
	}
	if req.RefundAmountMinor != *ev.ProviderRefundAmountMinor ||
		strings.ToUpper(strings.TrimSpace(ev.Currency)) != req.Currency {
		if err := tx.InsertWithdrawalRequestEvent(domain.WithdrawalRequestEvent{
			ID: domain.NewWithdrawalRequestEventID(), RequestID: req.ID, UserID: p.UserID,
			Actor: "stripe", ActorKind: "system", Action: "provider_refund_mismatch",
			Reason: "provider refund amount/currency does not match the approved request", CreatedAt: now,
		}); err != nil {
			return "", err
		}
		return "refund_amount_currency_mismatch", nil
	}
	if req.Status != domain.WithdrawalApproved && req.Status != domain.WithdrawalRefunded {
		return "refund_state", nil
	}
	var providerCreatedAt *time.Time
	if !ev.OccurredAt.IsZero() {
		v := ev.OccurredAt.UTC()
		providerCreatedAt = &v
	}
	var attemptID domain.WithdrawalRefundAttemptID
	if ev.WithdrawalRefundAttemptID != nil {
		attemptID = *ev.WithdrawalRefundAttemptID
	}
	if _, err := s.recordProviderRefundTx(ctx, tx, ProviderRefundInput{
		UserID: p.UserID, RequestID: req.ID, AttemptID: attemptID,
		ProviderRefundID: ev.ProviderRefundID,
		AmountMinor:      *ev.ProviderRefundAmountMinor, Currency: req.Currency,
		Status: ev.ProviderRefundStatus, ProviderCreatedAt: providerCreatedAt,
		Actor: "stripe", Reason: "provider refund event " + ev.Type,
		IdempotencyKey: ev.EventID,
	}, now); err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return "refund_conflict", nil
		}
		if errors.Is(err, ports.ErrWithdrawalState) {
			return "refund_state", nil
		}
		return "", err
	}
	return "provider_refund_" + ev.ProviderRefundStatus, nil
}

func (s *Service) applyRefundTx(tx ports.CreditTx, p *domain.Purchase, ev domain.PackPaymentEvent, now time.Time) (string, error) {
	if ev.RefundedAmountMinor == nil {
		return "noop", nil
	}
	refunded := *ev.RefundedAmountMinor
	if refunded < 0 {
		return "noop", nil
	}
	if refunded > p.RefundedAmountMinor {
		p.RefundedAmountMinor = refunded
	}
	total := p.PriceMinor
	if p.AmountTotalMinor != nil && *p.AmountTotalMinor > 0 {
		total = *p.AmountTotalMinor
	}
	if total > 0 && p.RefundedAmountMinor >= total {
		if p.Status != domain.PurchaseRefunded {
			p.Status = domain.PurchaseRefunded
		}
		if err := s.revokeAvailableTx(tx, p, now, "full refund"); err != nil {
			return "", err
		}
		return "refunded", nil
	}
	if p.RefundedAmountMinor > 0 {
		if p.Status != domain.PurchaseRefunded && p.Status != domain.PurchaseChargebackLost {
			p.Status = domain.PurchasePartiallyRefunded
		}
		return "partially_refunded", nil
	}
	return "noop", nil
}

// revokeAvailableTx appends one refund entry for a lot's unreserved available credits.
// Reserved/consumed credits are not rewritten and the lot becomes non-reservable through
// the purchase status. Repeated full-refund/lost-chargeback events are idempotent.
func (s *Service) revokeAvailableTx(tx ports.CreditTx, p *domain.Purchase, now time.Time, reason string) error {
	lot, ok, err := tx.FindLotByPurchaseID(p.ID)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	key := "refund:" + string(p.ID)
	if _, exists, err := tx.FindLedgerByIdempotencyKey(key); err != nil {
		return err
	} else if exists {
		return nil
	}
	// Expired credits are already unusable; only active available credits are revoked.
	if !now.Before(lot.ExpiresAt) {
		return nil
	}
	entries, err := tx.ListLedger(p.UserID)
	if err != nil {
		return err
	}
	available := rawAvailable(entriesByLot(entries)[lot.ID])
	if available <= 0 {
		return nil
	}
	entry := domain.CreditLedgerEntry{
		ID: domain.NewCreditLedgerEntryID(), UserID: p.UserID, LotID: lot.ID,
		PurchaseID: &p.ID, Kind: domain.CreditRefund, Credits: available,
		Actor: "stripe", Reason: reason, IdempotencyKey: key, CreatedAt: now,
	}
	return tx.InsertLedger(entry)
}

// Reconcile compares local purchases with provider state, including withdrawal requests,
// individual provider refunds and their refund-ledger effects. It never mutates credits.
func (s *Service) Reconcile(ctx context.Context, userID *domain.UserID) ([]ReconcileItem, error) {
	if s.Reconciler == nil {
		return nil, ports.ErrPaymentsUnavailable
	}
	var purchases []domain.Purchase
	var err error
	if userID != nil {
		purchases, err = s.Store.ListPurchases(ctx, *userID)
	} else {
		purchases, err = s.Store.ListAllPurchases(ctx)
	}
	if err != nil {
		return nil, err
	}
	purchases = s.visiblePurchases(purchases)
	sort.Slice(purchases, func(i, j int) bool {
		if !purchases[i].CreatedAt.Equal(purchases[j].CreatedAt) {
			return purchases[i].CreatedAt.After(purchases[j].CreatedAt)
		}
		return purchases[i].ID > purchases[j].ID
	})
	allRequests, err := s.Store.ListAllWithdrawalRequests(ctx)
	if err != nil {
		return nil, err
	}
	allRefunds, err := s.Store.ListAllProviderRefundRecords(ctx)
	if err != nil {
		return nil, err
	}
	allLedger, err := s.Store.ListAllLedger(ctx)
	if err != nil {
		return nil, err
	}
	allAttempts, err := s.Store.ListAllWithdrawalRefundAttempts(ctx)
	if err != nil {
		return nil, err
	}
	requestsByPurchase := make(map[domain.PurchaseID][]domain.WithdrawalRequest)
	for _, request := range allRequests {
		requestsByPurchase[request.PurchaseID] = append(requestsByPurchase[request.PurchaseID], request)
	}
	refundsByPurchase := make(map[domain.PurchaseID][]domain.ProviderRefundRecord)
	for _, refund := range allRefunds {
		refundsByPurchase[refund.PurchaseID] = append(refundsByPurchase[refund.PurchaseID], refund)
	}
	refundLedgerByPurchase := make(map[domain.PurchaseID][]domain.CreditLedgerEntry)
	for _, entry := range allLedger {
		if entry.Kind != domain.CreditRefund || entry.PurchaseID == nil {
			continue
		}
		refundLedgerByPurchase[*entry.PurchaseID] = append(refundLedgerByPurchase[*entry.PurchaseID], entry)
	}
	attemptsByPurchase := make(map[domain.PurchaseID][]domain.WithdrawalRefundAttempt)
	for _, attempt := range allAttempts {
		attemptsByPurchase[attempt.PurchaseID] = append(attemptsByPurchase[attempt.PurchaseID], attempt)
	}
	items := make([]ReconcileItem, 0, len(purchases))
	for _, p := range purchases {
		inspection, err := s.Reconciler.InspectPackPayment(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("reconcile purchase %s: %w", p.ID, err)
		}
		requests := requestsByPurchase[p.ID]
		localRefunds := refundsByPurchase[p.ID]
		refundLedger := refundLedgerByPurchase[p.ID]
		attempts := attemptsByPurchase[p.ID]
		mismatches := reconcileMismatches(p, inspection)
		mismatches = append(mismatches, reconcileWithdrawalMismatches(p, inspection, requests, attempts, localRefunds, refundLedger)...)
		items = append(items, ReconcileItem{
			Purchase: p, Provider: inspection,
			WithdrawalRequests: requests, RefundAttempts: attempts,
			LocalRefunds: localRefunds, RefundLedger: refundLedger,
			Mismatches: mismatches,
		})
	}
	return items, nil
}

// reconcileWithdrawalMismatches reports provider-success/local-settlement gaps, local
// refund/provider-missing gaps and amount/currency/status differences. It only reads the
// records handed in and never changes the ledger or a request.
func reconcileWithdrawalMismatches(p domain.Purchase, in domain.PackPaymentInspection, requests []domain.WithdrawalRequest, attempts []domain.WithdrawalRefundAttempt, localRefunds []domain.ProviderRefundRecord, refundLedger []domain.CreditLedgerEntry) []string {
	var mismatches []string
	for _, attempt := range attempts {
		switch attempt.State {
		case domain.RefundAttemptInProgress:
			// An in-progress/ambiguous attempt with no provider result blocks release and
			// must not disappear from reconciliation just because no provider row exists.
			mismatches = append(mismatches, "withdrawal_refund_attempt_in_progress:"+string(attempt.ID))
		case domain.RefundAttemptSubmitted:
			found := false
			for _, refund := range localRefunds {
				if refund.ProviderRefundID == attempt.ProviderRefundID &&
					(refund.Status == "pending" || refund.Status == "succeeded") {
					found = true
					break
				}
			}
			if !found {
				mismatches = append(mismatches, "withdrawal_refund_attempt_provider_missing:"+string(attempt.ID))
			}
		}
	}
	providerByID := make(map[string]domain.PackRefundInspection, len(in.Refunds))
	for _, refund := range in.Refunds {
		if refund.RefundID == "" {
			continue
		}
		providerByID[refund.RefundID] = refund
		if refund.Currency != "" && p.Currency != "" && !strings.EqualFold(refund.Currency, p.Currency) {
			mismatches = append(mismatches, "provider_refund_currency:"+refund.RefundID)
		}
	}
	localByID := make(map[string]domain.ProviderRefundRecord, len(localRefunds))
	for _, refund := range localRefunds {
		localByID[refund.ProviderRefundID] = refund
		provider, ok := providerByID[refund.ProviderRefundID]
		if !ok {
			mismatches = append(mismatches, "refund_missing_provider:"+refund.ProviderRefundID)
			continue
		}
		if provider.AmountMinor != refund.AmountMinor {
			mismatches = append(mismatches, "refund_amount:"+refund.ProviderRefundID)
		}
		if provider.Currency != "" && refund.Currency != "" && !strings.EqualFold(provider.Currency, refund.Currency) {
			mismatches = append(mismatches, "refund_currency:"+refund.ProviderRefundID)
		}
		if provider.Status != refund.Status {
			mismatches = append(mismatches, "refund_status:"+refund.ProviderRefundID)
		}
	}
	for id := range providerByID {
		if _, ok := localByID[id]; !ok {
			mismatches = append(mismatches, "provider_refund_missing_local:"+id)
		}
	}
	for _, request := range requests {
		providerSucceeded := false
		localSucceeded := false
		for _, provider := range in.Refunds {
			if provider.WithdrawalRequestID != nil && *provider.WithdrawalRequestID == request.ID && provider.Status == "succeeded" {
				providerSucceeded = true
			}
		}
		for _, local := range localRefunds {
			if local.RequestID != request.ID {
				continue
			}
			if local.Status == "succeeded" {
				localSucceeded = true
			}
			if provider, ok := providerByID[local.ProviderRefundID]; ok && provider.Status == "succeeded" {
				providerSucceeded = true
			}
		}
		if providerSucceeded || localSucceeded {
			if request.Status != domain.WithdrawalRefunded {
				mismatches = append(mismatches, "withdrawal_not_settled:"+string(request.ID))
			}
			if providerSucceeded && !localSucceeded {
				mismatches = append(mismatches, "withdrawal_provider_success_local_missing:"+string(request.ID))
			}
		}
		if request.Status == domain.WithdrawalRefunded {
			if !providerSucceeded && !localSucceeded {
				mismatches = append(mismatches, "withdrawal_refund_missing_provider:"+string(request.ID))
			}
			if request.UnusedCredits > 0 {
				cancelled := false
				for _, entry := range refundLedger {
					if entry.IdempotencyKey == "withdrawal_refund:"+string(request.ID) ||
						entry.IdempotencyKey == "refund:"+string(p.ID) {
						cancelled = true
						break
					}
				}
				if !cancelled {
					mismatches = append(mismatches, "withdrawal_refund_credits:"+string(request.ID))
				}
			}
		}
	}
	return mismatches
}

func reconcileMismatches(p domain.Purchase, in domain.PackPaymentInspection) []string {
	var mismatches []string
	if p.StripeCheckoutSessionID != "" && in.SessionID != "" && p.StripeCheckoutSessionID != in.SessionID {
		mismatches = append(mismatches, "session_id")
	}
	if p.StripePaymentIntentID != "" && in.PaymentIntentID != "" && p.StripePaymentIntentID != in.PaymentIntentID {
		mismatches = append(mismatches, "payment_intent_id")
	}
	if in.Currency != "" && strings.ToUpper(in.Currency) != p.Currency {
		mismatches = append(mismatches, "currency")
	}
	if p.AmountTotalMinor != nil && in.AmountTotalMinor != 0 && *p.AmountTotalMinor != in.AmountTotalMinor {
		mismatches = append(mismatches, "amount_total")
	}
	if p.RefundedAmountMinor != in.RefundedAmountMinor {
		mismatches = append(mismatches, "refunded_amount")
	}
	if !strings.EqualFold(strings.TrimSpace(p.StripeDisputeStatus), strings.TrimSpace(in.DisputeStatus)) {
		mismatches = append(mismatches, "dispute_status")
	}
	if strings.TrimSpace(in.DisputeID) != "" && p.StripeDisputeID != in.DisputeID {
		mismatches = append(mismatches, "dispute_id")
	}
	if p.StripeReceiptURL != "" && in.ReceiptURL != "" && p.StripeReceiptURL != in.ReceiptURL {
		mismatches = append(mismatches, "receipt_url")
	}
	paidLocal := p.Status == domain.PurchasePaid || p.Status == domain.PurchasePartiallyRefunded ||
		p.Status == domain.PurchaseRefunded || p.Status == domain.PurchaseChargebackOpen ||
		p.Status == domain.PurchaseChargebackWon || p.Status == domain.PurchaseChargebackLost
	paidProvider := strings.EqualFold(in.PaymentStatus, "paid") || in.RefundedAmountMinor > 0
	if paidLocal != paidProvider && in.PaymentStatus != "" {
		mismatches = append(mismatches, "payment_status")
	}
	if p.Status == domain.PurchaseNeedsReview {
		mismatches = append(mismatches, "needs_review")
	}
	return mismatches
}
