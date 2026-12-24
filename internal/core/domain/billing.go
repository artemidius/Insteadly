package domain

import "time"

// BillingInfo mirrors the small part of Stripe Billing that the app needs to act on.
// Stripe remains the source of truth; this record only links an account to its customer
// and shows the latest subscription/invoice state to the signed-in user.
type BillingInfo struct {
	CustomerID          string     `json:"customer_id,omitempty"`
	SubscriptionID      string     `json:"subscription_id,omitempty"`
	SubscriptionStatus  string     `json:"subscription_status,omitempty"`
	CurrentPeriodEnd    *time.Time `json:"current_period_end,omitempty"`
	LatestInvoiceID     string     `json:"latest_invoice_id,omitempty"`
	LatestInvoiceStatus string     `json:"latest_invoice_status,omitempty"`
	LatestInvoiceURL    string     `json:"latest_invoice_url,omitempty"`
}

// InvoiceRequest is one standalone, net-terms invoice for an account. AmountCents is in
// the currency's smallest unit.
type InvoiceRequest struct {
	Description  string
	AmountCents  int64
	Currency     string
	DaysUntilDue int64
}

// InvoiceResult is the durable Stripe identity of a created invoice.
type InvoiceResult struct {
	CustomerID       string `json:"customer_id"`
	InvoiceID        string `json:"invoice_id"`
	Status           string `json:"status"`
	HostedInvoiceURL string `json:"hosted_invoice_url"`
}

// BillingEvent is a signature-verified Stripe Billing webhook change. Empty fields are
// not an instruction to clear stored state.
type BillingEvent struct {
	UserID             UserID
	CustomerID         string
	SubscriptionID     string
	SubscriptionStatus string
	CurrentPeriodEnd   *time.Time
	InvoiceID          string
	InvoiceStatus      string
	InvoiceURL         string
}

// BillingActive reports whether a Stripe subscription status should block starting a
// second subscription. Canceled and expired subscriptions may be replaced.
func (b *BillingInfo) BillingActive() bool {
	if b == nil {
		return false
	}
	switch b.SubscriptionStatus {
	case "active", "trialing", "past_due", "unpaid", "paused":
		return true
	default:
		return false
	}
}
