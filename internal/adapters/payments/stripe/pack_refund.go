package stripe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v87"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// refundNotSubmitted wraps a definitive pre-create failure. The caller knows no provider
// refund-create call was sent and may mark the durable attempt failed. A provider 4xx is
// also definitive (Stripe rejected the create before making a refund); network/timeout and
// 5xx responses remain ambiguous and must retain the attempt.
func refundNotSubmitted(err error) error {
	return fmt.Errorf("%w: %w", ports.ErrRefundNotSubmitted, err)
}

func stripeCreateRefundRejected(err error) bool {
	var stripeErr *stripe.Error
	if errors.As(err, &stripeErr) {
		return stripeErr.HTTPStatusCode >= 400 && stripeErr.HTTPStatusCode < 500
	}
	return false
}

// normalizeRefundStatus maps provider refund states to the four statuses the financial
// record and UI support. requires_action means the refund is not settled and still needs
// no local cancellation, so it is held as pending; the provider remains the source of
// truth for the exact state through reconciliation.
func normalizeRefundStatus(status stripe.RefundStatus) (string, bool) {
	switch status {
	case stripe.RefundStatusSucceeded:
		return "succeeded", true
	case stripe.RefundStatusFailed:
		return "failed", true
	case stripe.RefundStatusCanceled:
		return "canceled", true
	case stripe.RefundStatusPending, stripe.RefundStatusRequiresAction:
		return "pending", true
	default:
		return "", false
	}
}

func withdrawalRequestIDFromMetadata(metadata map[string]string) *domain.WithdrawalRequestID {
	if id := strings.TrimSpace(metadata["withdrawal_request_id"]); id != "" {
		v := domain.WithdrawalRequestID(id)
		return &v
	}
	return nil
}

func withdrawalRefundAttemptIDFromMetadata(metadata map[string]string) *domain.WithdrawalRefundAttemptID {
	if id := strings.TrimSpace(metadata["withdrawal_refund_attempt_id"]); id != "" {
		v := domain.WithdrawalRefundAttemptID(id)
		return &v
	}
	return nil
}

// CreatePackRefund creates the explicit operator refund for an approved withdrawal. It
// targets only the purchase's stored PaymentIntent (refunds return to the original payment
// method; no alternative transfer or raw card data exists here). The provider idempotency
// key is derived from the withdrawal request, never from an operator key or a new attempt,
// so a retry after a lost response resolves to the same provider refund. Metadata links
// the refund back to the purchase and request for signed events and reconciliation.
func (a *PackAdapter) CreatePackRefund(ctx context.Context, in domain.PackRefundInput) (domain.PackRefundResult, error) {
	if in.Purchase.Mode != a.cfg.Mode {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: purchase mode does not match the adapter mode"))
	}
	if strings.TrimSpace(string(in.Purchase.ID)) == "" {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: purchase id is required"))
	}
	if strings.TrimSpace(string(in.WithdrawalRequestID)) == "" {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: withdrawal request id is required"))
	}
	if in.AmountMinor <= 0 {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: refund amount must be positive"))
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" || currency != strings.ToUpper(strings.TrimSpace(in.Purchase.Currency)) {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: refund currency does not match the purchase"))
	}
	paymentIntentID := strings.TrimSpace(in.Purchase.StripePaymentIntentID)
	if paymentIntentID == "" {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: purchase has no stored payment intent"))
	}
	paymentIntent, err := a.client.V1PaymentIntents.Retrieve(ctx, paymentIntentID, nil)
	if err != nil {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: retrieve payment intent: %w", err))
	}
	if !a.livemodeMatches(paymentIntent.Livemode) {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: payment intent livemode does not match the adapter mode"))
	}
	if !strings.EqualFold(string(paymentIntent.Currency), currency) {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: payment intent currency does not match the refund"))
	}
	if paymentIntent.Status != "" && paymentIntent.Status != stripe.PaymentIntentStatusSucceeded {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: payment intent is not in a refundable state"))
	}
	if paymentIntent.AmountReceived <= 0 {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: payment intent has no captured amount"))
	}
	if in.AmountMinor > paymentIntent.AmountReceived {
		return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: refund amount exceeds the captured payment intent amount"))
	}
	metadata := map[string]string{
		"purchase_id":           string(in.Purchase.ID),
		"withdrawal_request_id": string(in.WithdrawalRequestID),
	}
	if attemptID := strings.TrimSpace(string(in.AttemptID)); attemptID != "" {
		metadata["withdrawal_refund_attempt_id"] = attemptID
	}
	params := &stripe.RefundCreateParams{
		PaymentIntent: stripe.String(paymentIntentID),
		Amount:        stripe.Int64(in.AmountMinor),
		Metadata:      metadata,
	}
	idempotencyKey := strings.TrimSpace(in.ProviderIdempotencyKey)
	if idempotencyKey == "" {
		// Compatibility fallback for a direct adapter call that does not carry an explicit
		// attempt: attempt 1 keeps the original request-derived key.
		idempotencyKey = "pack-refund:" + string(in.WithdrawalRequestID)
	}
	params.SetIdempotencyKey(idempotencyKey)
	refund, err := a.client.V1Refunds.Create(ctx, params)
	if err != nil {
		if stripeCreateRefundRejected(err) {
			return domain.PackRefundResult{}, refundNotSubmitted(fmt.Errorf("stripe pack: create refund rejected: %w", err))
		}
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: create refund: %w", err)
	}
	if strings.TrimSpace(refund.ID) == "" {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund response has no id")
	}
	// Stripe's Refund object exposes no livemode field; the stored PaymentIntent was
	// verified in the adapter's mode above and the refund is against that PaymentIntent.
	if refund.Amount != in.AmountMinor {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund amount does not match the approved amount")
	}
	if !strings.EqualFold(string(refund.Currency), currency) {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund currency does not match the approved currency")
	}
	if refund.PaymentIntent == nil || strings.TrimSpace(refund.PaymentIntent.ID) == "" {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund response has no payment intent")
	}
	if refund.PaymentIntent.ID != paymentIntentID {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund payment intent does not match the purchase")
	}
	status, ok := normalizeRefundStatus(refund.Status)
	if !ok {
		return domain.PackRefundResult{}, fmt.Errorf("stripe pack: refund has unsupported status %q", refund.Status)
	}
	var createdAt *time.Time
	if refund.Created > 0 {
		v := time.Unix(refund.Created, 0).UTC()
		createdAt = &v
	}
	return domain.PackRefundResult{
		RefundID: refund.ID, AmountMinor: refund.Amount, Currency: currency,
		Status: status, CreatedAt: createdAt,
	}, nil
}

func refundInspectionFromStripe(refund *stripe.Refund) domain.PackRefundInspection {
	status, ok := normalizeRefundStatus(refund.Status)
	if !ok {
		status = string(refund.Status)
	}
	return domain.PackRefundInspection{
		RefundID:                  refund.ID,
		WithdrawalRequestID:       withdrawalRequestIDFromMetadata(refund.Metadata),
		WithdrawalRefundAttemptID: withdrawalRefundAttemptIDFromMetadata(refund.Metadata),
		AmountMinor:               refund.Amount,
		Currency:                  strings.ToUpper(string(refund.Currency)),
		Status:                    status,
		CreatedAt:                 refundCreatedAt(refund.Created),
	}
}

func refundCreatedAt(created int64) *time.Time {
	if created <= 0 {
		return nil
	}
	v := time.Unix(created, 0).UTC()
	return &v
}
