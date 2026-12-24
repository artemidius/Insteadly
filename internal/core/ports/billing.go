package ports

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Billing starts and reconciles Stripe Billing/Invoicing flows for one account.
type Billing interface {
	// CreateSubscriptionCheckout starts a hosted recurring Checkout session and returns
	// its redirect URL. An empty idempotencyKey lets the adapter generate one.
	CreateSubscriptionCheckout(ctx context.Context, user domain.User, idempotencyKey string) (string, error)

	// CreatePortalSession returns a Customer Portal URL for an existing Stripe customer.
	CreatePortalSession(ctx context.Context, user domain.User, idempotencyKey string) (string, error)

	// CreateInvoice creates, finalizes, and sends one standalone invoice. The returned
	// customer ID must be persisted by the caller when the account did not already have
	// one. An empty idempotencyKey is rejected by the implementation.
	CreateInvoice(ctx context.Context, user domain.User, req domain.InvoiceRequest, idempotencyKey string) (domain.InvoiceResult, error)

	// HandleBillingWebhook verifies and normalizes a Stripe Billing/Invoicing event.
	// Events the adapter does not act on produce a zero BillingEvent.
	HandleBillingWebhook(ctx context.Context, payload []byte, signature string) (domain.BillingEvent, error)
}
