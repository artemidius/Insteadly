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
		outcome, err := s.applyEventTx(tx, &current, ev, now)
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

func (s *Service) applyEventTx(tx ports.CreditTx, p *domain.Purchase, ev domain.PackPaymentEvent, now time.Time) (string, error) {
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

// Reconcile compares local purchases with provider state. It never mutates credits.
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
	items := make([]ReconcileItem, 0, len(purchases))
	for _, p := range purchases {
		inspection, err := s.Reconciler.InspectPackPayment(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("reconcile purchase %s: %w", p.ID, err)
		}
		items = append(items, ReconcileItem{
			Purchase: p, Provider: inspection,
			Mismatches: reconcileMismatches(p, inspection),
		})
	}
	return items, nil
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
