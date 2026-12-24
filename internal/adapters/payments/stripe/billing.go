package stripe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	// Integration identifiers tag this app's Checkout flows in the Dashboard. The suffix
	// is the required short random label; it is not a secret or an idempotency key.
	orderCheckoutIntegrationIdentifier   = "insteadly_orders_a1b2c3d4"
	billingCheckoutIntegrationIdentifier = "insteadly_billing_e5f6g7h8"
)

// CreateSubscriptionCheckout creates a Stripe-hosted Billing Checkout Session and returns
// its URL. It does not create the Stripe customer locally: Stripe creates the customer
// and the signed checkout.session.completed webhook stores its id.
func (a *Adapter) CreateSubscriptionCheckout(ctx context.Context, user domain.User, idempotencyKey string) (string, error) {
	if a.cfg.SubscriptionPriceID == "" {
		return "", fmt.Errorf("stripe: subscription price id is not configured: %w", ports.ErrNotImplemented)
	}
	if strings.TrimSpace(string(user.ID)) == "" {
		return "", fmt.Errorf("stripe: user id is required")
	}
	params := &stripe.CheckoutSessionCreateParams{
		Mode:                  stripe.String(string(stripe.CheckoutSessionModeSubscription)),
		SuccessURL:            stripe.String(addQuery(a.cfg.SuccessURL, "billing", "success")),
		CancelURL:             stripe.String(a.cfg.SuccessURL),
		ClientReferenceID:     stripe.String(string(user.ID)),
		IntegrationIdentifier: stripe.String(billingCheckoutIntegrationIdentifier),
		ManagedPayments: &stripe.CheckoutSessionCreateManagedPaymentsParams{
			Enabled: stripe.Bool(false),
		},
		LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{
			Price:    stripe.String(a.cfg.SubscriptionPriceID),
			Quantity: stripe.Int64(1),
		}},
		Metadata: map[string]string{"user_id": string(user.ID), "flow": "billing"},
		SubscriptionData: &stripe.CheckoutSessionCreateSubscriptionDataParams{
			Metadata: map[string]string{"user_id": string(user.ID)},
			BillingMode: &stripe.CheckoutSessionCreateSubscriptionDataBillingModeParams{
				Flexible: &stripe.CheckoutSessionCreateSubscriptionDataBillingModeFlexibleParams{},
			},
		},
	}
	if user.Billing != nil && strings.TrimSpace(user.Billing.CustomerID) != "" {
		params.Customer = stripe.String(strings.TrimSpace(user.Billing.CustomerID))
	} else {
		params.CustomerEmail = stripe.String(user.Email)
	}
	if idempotencyKey != "" {
		params.SetIdempotencyKey("insteadly:checkout:" + string(user.ID) + ":" + idempotencyKey)
	}
	session, err := a.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return "", fmt.Errorf("stripe: create subscription checkout session: %w", err)
	}
	if strings.TrimSpace(session.URL) == "" {
		return "", fmt.Errorf("stripe: subscription checkout session %s has no URL", session.ID)
	}
	return session.URL, nil
}

// CreatePortalSession returns a Customer Portal URL for the account's Stripe customer.
func (a *Adapter) CreatePortalSession(ctx context.Context, user domain.User, idempotencyKey string) (string, error) {
	if user.Billing == nil || strings.TrimSpace(user.Billing.CustomerID) == "" {
		return "", fmt.Errorf("stripe: account has no Stripe customer: %w", ports.ErrNotFound)
	}
	params := &stripe.BillingPortalSessionCreateParams{
		Customer:  stripe.String(strings.TrimSpace(user.Billing.CustomerID)),
		ReturnURL: stripe.String(a.cfg.SuccessURL),
	}
	if idempotencyKey != "" {
		params.SetIdempotencyKey("insteadly:portal:" + string(user.ID) + ":" + idempotencyKey)
	}
	session, err := a.client.V1BillingPortalSessions.Create(ctx, params)
	if err != nil {
		return "", fmt.Errorf("stripe: create customer portal session: %w", err)
	}
	if strings.TrimSpace(session.URL) == "" {
		return "", fmt.Errorf("stripe: customer portal session %s has no URL", session.ID)
	}
	return session.URL, nil
}

// CreateInvoice creates and sends one standalone net-terms invoice. It creates a Stripe
// customer when the account has none, and returns that id so the caller can persist it.
func (a *Adapter) CreateInvoice(ctx context.Context, user domain.User, req domain.InvoiceRequest, idempotencyKey string) (domain.InvoiceResult, error) {
	req.Currency = strings.ToLower(strings.TrimSpace(req.Currency))
	if req.Currency == "" {
		req.Currency = "eur"
	}
	req.Description = strings.TrimSpace(req.Description)
	switch {
	case strings.TrimSpace(string(user.ID)) == "":
		return domain.InvoiceResult{}, fmt.Errorf("stripe: user id is required")
	case req.Description == "":
		return domain.InvoiceResult{}, fmt.Errorf("stripe: invoice description is required")
	case req.AmountCents <= 0:
		return domain.InvoiceResult{}, fmt.Errorf("stripe: invoice amount must be positive")
	case len(req.Currency) != 3:
		return domain.InvoiceResult{}, fmt.Errorf("stripe: invoice currency must be a three-letter code")
	case req.DaysUntilDue <= 0:
		return domain.InvoiceResult{}, fmt.Errorf("stripe: invoice days_until_due must be positive")
	case strings.TrimSpace(idempotencyKey) == "":
		return domain.InvoiceResult{}, fmt.Errorf("stripe: invoice idempotency key is required")
	}

	customerID := ""
	if user.Billing != nil {
		customerID = strings.TrimSpace(user.Billing.CustomerID)
	}
	if customerID == "" {
		customerParams := &stripe.CustomerCreateParams{
			Email:    stripe.String(user.Email),
			Metadata: map[string]string{"user_id": string(user.ID)},
		}
		customerParams.SetIdempotencyKey("insteadly:invoice:" + string(user.ID) + ":" + idempotencyKey + ":customer")
		customer, err := a.client.V1Customers.Create(ctx, customerParams)
		if err != nil {
			return domain.InvoiceResult{}, fmt.Errorf("stripe: create invoice customer: %w", err)
		}
		customerID = customer.ID
	}

	itemParams := &stripe.InvoiceItemCreateParams{
		Customer:    stripe.String(customerID),
		Amount:      stripe.Int64(req.AmountCents),
		Currency:    stripe.String(req.Currency),
		Description: stripe.String(req.Description),
		Metadata:    map[string]string{"user_id": string(user.ID)},
	}
	itemParams.SetIdempotencyKey("insteadly:invoice:" + string(user.ID) + ":" + idempotencyKey + ":item")
	if _, err := a.client.V1InvoiceItems.Create(ctx, itemParams); err != nil {
		return domain.InvoiceResult{}, fmt.Errorf("stripe: create invoice item: %w", err)
	}

	invoiceParams := &stripe.InvoiceCreateParams{
		Customer:                    stripe.String(customerID),
		Currency:                    stripe.String(req.Currency),
		CollectionMethod:            stripe.String("send_invoice"),
		DaysUntilDue:                stripe.Int64(req.DaysUntilDue),
		Description:                 stripe.String(req.Description),
		Metadata:                    map[string]string{"user_id": string(user.ID)},
		PendingInvoiceItemsBehavior: stripe.String("include"),
	}
	invoiceParams.SetIdempotencyKey("insteadly:invoice:" + string(user.ID) + ":" + idempotencyKey + ":invoice")
	invoice, err := a.client.V1Invoices.Create(ctx, invoiceParams)
	if err != nil {
		return domain.InvoiceResult{}, fmt.Errorf("stripe: create invoice: %w", err)
	}

	if invoice.Status == stripe.InvoiceStatusDraft {
		finalizeParams := &stripe.InvoiceFinalizeInvoiceParams{}
		finalizeParams.SetIdempotencyKey("insteadly:invoice:" + string(user.ID) + ":" + idempotencyKey + ":finalize")
		invoice, err = a.client.V1Invoices.FinalizeInvoice(ctx, invoice.ID, finalizeParams)
		if err != nil {
			return domain.InvoiceResult{}, fmt.Errorf("stripe: finalize invoice: %w", err)
		}
	}
	if invoice.Status == stripe.InvoiceStatusOpen {
		sendParams := &stripe.InvoiceSendInvoiceParams{}
		sendParams.SetIdempotencyKey("insteadly:invoice:" + string(user.ID) + ":" + idempotencyKey + ":send")
		invoice, err = a.client.V1Invoices.SendInvoice(ctx, invoice.ID, sendParams)
		if err != nil {
			return domain.InvoiceResult{}, fmt.Errorf("stripe: send invoice: %w", err)
		}
	}

	return domain.InvoiceResult{
		CustomerID:       customerID,
		InvoiceID:        invoice.ID,
		Status:           string(invoice.Status),
		HostedInvoiceURL: invoice.HostedInvoiceURL,
	}, nil
}

// HandleBillingWebhook verifies and normalizes Stripe Billing and Invoicing webhook events.
// The current subscription/invoice object is retrieved from Stripe rather than trusting
// the event snapshot, so duplicate or out-of-order delivery converges on the same state.
func (a *Adapter) HandleBillingWebhook(ctx context.Context, payload []byte, signature string) (domain.BillingEvent, error) {
	event, err := webhook.ConstructEventWithOptions(payload, signature, a.cfg.WebhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: verify billing webhook: %w: %w", ports.ErrInvalidWebhookSignature, err)
	}
	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted:
		return a.billingCheckoutEvent(ctx, event)
	case stripe.EventTypeCustomerSubscriptionCreated,
		stripe.EventTypeCustomerSubscriptionUpdated,
		stripe.EventTypeCustomerSubscriptionDeleted:
		return a.billingSubscriptionEvent(ctx, event)
	case stripe.EventTypeInvoicePaid, stripe.EventTypeInvoicePaymentFailed:
		return a.billingInvoiceEvent(ctx, event)
	default:
		a.log.Debug("stripe: ignoring billing webhook event", "type", string(event.Type))
		return domain.BillingEvent{}, nil
	}
}

func (a *Adapter) billingCheckoutEvent(ctx context.Context, event stripe.Event) (domain.BillingEvent, error) {
	if event.Data == nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: billing checkout event has no data")
	}
	var session stripe.CheckoutSession
	if err := json.Unmarshal(event.Data.Raw, &session); err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: decode billing checkout session: %w", err)
	}
	if session.Mode != stripe.CheckoutSessionModeSubscription {
		return domain.BillingEvent{}, nil
	}
	userID := strings.TrimSpace(session.Metadata["user_id"])
	if userID == "" {
		userID = strings.TrimSpace(session.ClientReferenceID)
	}
	result := domain.BillingEvent{}
	if session.Customer != nil {
		result.CustomerID = strings.TrimSpace(session.Customer.ID)
	}
	if session.Subscription == nil || strings.TrimSpace(session.Subscription.ID) == "" {
		if userID == "" {
			a.log.Warn("stripe: billing checkout completed without a user or subscription reference", "session_id", session.ID)
			return domain.BillingEvent{}, nil
		}
		result.UserID = domain.UserID(userID)
		return result, nil
	}
	subscription, err := a.client.V1Subscriptions.Retrieve(ctx, session.Subscription.ID, &stripe.SubscriptionRetrieveParams{})
	if err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: retrieve checkout subscription: %w", err)
	}
	subscriptionUserID := strings.TrimSpace(subscription.Metadata["user_id"])
	switch {
	case userID != "" && subscriptionUserID != "" && userID != subscriptionUserID:
		return domain.BillingEvent{}, fmt.Errorf("stripe: checkout user %q does not match subscription user %q", userID, subscriptionUserID)
	case userID == "":
		userID = subscriptionUserID
	}
	if userID == "" {
		a.log.Warn("stripe: billing checkout completed without a user reference", "session_id", session.ID)
		return domain.BillingEvent{}, nil
	}

	result = billingEventFromSubscription(subscription)
	result.UserID = domain.UserID(userID)
	if result.CustomerID == "" && session.Customer != nil {
		result.CustomerID = session.Customer.ID
	}
	if session.Invoice != nil {
		result.InvoiceID = session.Invoice.ID
		result.InvoiceStatus = string(session.Invoice.Status)
		result.InvoiceURL = session.Invoice.HostedInvoiceURL
	}
	return result, nil
}

func (a *Adapter) billingSubscriptionEvent(ctx context.Context, event stripe.Event) (domain.BillingEvent, error) {
	if event.Data == nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: subscription event has no data")
	}
	var eventSubscription stripe.Subscription
	if err := json.Unmarshal(event.Data.Raw, &eventSubscription); err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: decode subscription event: %w", err)
	}
	if strings.TrimSpace(eventSubscription.ID) == "" {
		return domain.BillingEvent{}, fmt.Errorf("stripe: subscription event has no subscription id")
	}
	subscription, err := a.client.V1Subscriptions.Retrieve(ctx, eventSubscription.ID, &stripe.SubscriptionRetrieveParams{})
	if err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: retrieve subscription: %w", err)
	}
	userID := strings.TrimSpace(subscription.Metadata["user_id"])
	eventUserID := strings.TrimSpace(eventSubscription.Metadata["user_id"])
	switch {
	case userID != "" && eventUserID != "" && userID != eventUserID:
		return domain.BillingEvent{}, fmt.Errorf("stripe: subscription user mismatch during webhook")
	case userID == "":
		userID = eventUserID
	}
	if userID == "" {
		a.log.Warn("stripe: subscription event without a user reference", "subscription_id", subscription.ID)
		return domain.BillingEvent{}, nil
	}
	result := billingEventFromSubscription(subscription)
	result.UserID = domain.UserID(userID)
	return result, nil
}

func (a *Adapter) billingInvoiceEvent(ctx context.Context, event stripe.Event) (domain.BillingEvent, error) {
	if event.Data == nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: invoice event has no data")
	}
	var eventInvoice stripe.Invoice
	if err := json.Unmarshal(event.Data.Raw, &eventInvoice); err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: decode invoice event: %w", err)
	}
	if strings.TrimSpace(eventInvoice.ID) == "" {
		return domain.BillingEvent{}, fmt.Errorf("stripe: invoice event has no invoice id")
	}
	invoice, err := a.client.V1Invoices.Retrieve(ctx, eventInvoice.ID, &stripe.InvoiceRetrieveParams{})
	if err != nil {
		return domain.BillingEvent{}, fmt.Errorf("stripe: retrieve invoice: %w", err)
	}
	userID := invoiceUserID(invoice)
	eventUserID := invoiceUserID(&eventInvoice)
	switch {
	case userID != "" && eventUserID != "" && userID != eventUserID:
		return domain.BillingEvent{}, fmt.Errorf("stripe: invoice user mismatch during webhook")
	case userID == "":
		userID = eventUserID
	}
	if userID == "" {
		a.log.Warn("stripe: invoice event without a user reference", "invoice_id", invoice.ID)
		return domain.BillingEvent{}, nil
	}
	result := domain.BillingEvent{
		UserID:        domain.UserID(userID),
		InvoiceID:     invoice.ID,
		InvoiceStatus: string(invoice.Status),
		InvoiceURL:    invoice.HostedInvoiceURL,
	}
	if invoice.Customer != nil {
		result.CustomerID = invoice.Customer.ID
	}
	if invoice.Parent != nil && invoice.Parent.SubscriptionDetails != nil && invoice.Parent.SubscriptionDetails.Subscription != nil {
		result.SubscriptionID = invoice.Parent.SubscriptionDetails.Subscription.ID
	}
	return result, nil
}

func billingEventFromSubscription(subscription *stripe.Subscription) domain.BillingEvent {
	if subscription == nil {
		return domain.BillingEvent{}
	}
	result := domain.BillingEvent{
		SubscriptionID:     subscription.ID,
		SubscriptionStatus: string(subscription.Status),
		CurrentPeriodEnd:   subscriptionPeriodEnd(subscription),
	}
	if subscription.Customer != nil {
		result.CustomerID = subscription.Customer.ID
	}
	return result
}

func subscriptionPeriodEnd(subscription *stripe.Subscription) *time.Time {
	if subscription == nil || subscription.Items == nil {
		return nil
	}
	var end int64
	for _, item := range subscription.Items.Data {
		if item.CurrentPeriodEnd > end {
			end = item.CurrentPeriodEnd
		}
	}
	if end <= 0 {
		return nil
	}
	periodEnd := time.Unix(end, 0).UTC()
	return &periodEnd
}

func invoiceUserID(invoice *stripe.Invoice) string {
	if invoice == nil {
		return ""
	}
	if userID := strings.TrimSpace(invoice.Metadata["user_id"]); userID != "" {
		return userID
	}
	if invoice.Parent != nil && invoice.Parent.SubscriptionDetails != nil {
		return strings.TrimSpace(invoice.Parent.SubscriptionDetails.Metadata["user_id"])
	}
	return ""
}

// addQuery adds a query parameter while preserving any existing query string.
func addQuery(base, key, value string) string {
	base = strings.TrimRight(base, "/")
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
	}
	return base + separator + url.QueryEscape(key) + "=" + url.QueryEscape(value)
}
