package stripe

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// PackConfig configures the separate call-pack payment adapter. SecretKey must be a
// test-mode key; WebhookSecret is the separate pack endpoint secret and is never logged.
type PackConfig struct {
	SecretKey     string // sk_test_… (secret; never logged)
	WebhookSecret string // whsec_… for /webhooks/payments/stripe/credits (secret)
	PublicURL     string // server origin for Checkout success/cancel URLs
	BaseURL       string // test-only API origin override (fake server); "" = Stripe default
	Logger        *slog.Logger
}

// PackAdapter is the test-mode Stripe implementation of ports.CallPackPayments and the
// optional reconciliation read seam. It uses one-time Checkout only: no subscriptions,
// trials, coupons, card data or charge API.
type PackAdapter struct {
	cfg    PackConfig
	client *stripe.Client
	log    *slog.Logger
}

var _ ports.CallPackPayments = (*PackAdapter)(nil)
var _ ports.PackPaymentReconciler = (*PackAdapter)(nil)

// NewPackAdapter validates the test-mode configuration and builds a Stripe client. It
// performs no network I/O and rejects live/restricted-live keys.
func NewPackAdapter(cfg PackConfig) (*PackAdapter, error) {
	cfg.SecretKey = strings.TrimSpace(cfg.SecretKey)
	cfg.WebhookSecret = strings.TrimSpace(cfg.WebhookSecret)
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)
	switch {
	case cfg.SecretKey == "":
		return nil, fmt.Errorf("stripe pack: secret key is required")
	case !strings.HasPrefix(cfg.SecretKey, "sk_test_"):
		return nil, fmt.Errorf("stripe pack: a test-mode secret key is required")
	case cfg.PublicURL == "":
		return nil, fmt.Errorf("stripe pack: public url is required")
	}
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("stripe pack: public url must be an absolute http(s) URL")
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(nopWriter{}, nil))
	}
	client := stripe.NewClient(cfg.SecretKey)
	if cfg.BaseURL != "" {
		base, err := url.Parse(cfg.BaseURL)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
			return nil, fmt.Errorf("stripe pack: base url must be an absolute http(s) URL")
		}
		backends := stripe.NewBackendsWithConfig(&stripe.BackendConfig{
			URL:               stripe.String(cfg.BaseURL),
			MaxNetworkRetries: stripe.Int64(0),
			EnableTelemetry:   stripe.Bool(false),
		})
		client = stripe.NewClient(cfg.SecretKey, stripe.WithBackends(backends))
	}
	return &PackAdapter{cfg: cfg, client: client, log: log}, nil
}

// CreatePackCheckout creates a one-time Checkout Session with fixed quantity 1 and a
// server Price ID. The Stripe idempotency key is derived from the purchase so a retry
// returns the same session.
func (a *PackAdapter) CreatePackCheckout(ctx context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error) {
	if strings.TrimSpace(in.PriceID) == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: price id is required")
	}
	if strings.TrimSpace(string(in.Purchase.ID)) == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: purchase id is required")
	}
	metadata := map[string]string{
		"purchase_id":   string(in.Purchase.ID),
		"offer_id":      in.Purchase.OfferID,
		"offer_version": in.Purchase.OfferVersion,
		"market_id":     in.Purchase.MarketID,
	}
	params := &stripe.CheckoutSessionCreateParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:        stripe.String(a.successURL(in.Purchase.ID)),
		CancelURL:         stripe.String(a.cancelURL()),
		ClientReferenceID: stripe.String(string(in.Purchase.ID)),
		LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{
			Price:    stripe.String(in.PriceID),
			Quantity: stripe.Int64(1),
		}},
		Metadata: metadata,
		PaymentIntentData: &stripe.CheckoutSessionCreatePaymentIntentDataParams{
			Metadata: metadata,
		},
		// Test-mode workaround: this Stripe account enables Managed Payments by default,
		// which rejects catalogue test Prices without a product tax code. Final tax,
		// Managed Payments and live setup remain open decisions; no tax code is invented.
		ManagedPayments: &stripe.CheckoutSessionCreateManagedPaymentsParams{
			Enabled: stripe.Bool(false),
		},
	}
	params.SetIdempotencyKey("pack-checkout:" + string(in.Purchase.ID))
	session, err := a.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: create checkout session: %w", err)
	}
	if strings.TrimSpace(session.ID) == "" || strings.TrimSpace(session.URL) == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: checkout session is incomplete")
	}
	return domain.PackCheckoutSession{URL: session.URL, SessionID: session.ID}, nil
}

// RetrievePackCheckout retrieves the purchase's existing Checkout Session. A purchase
// cannot be recreated into a second payable session.
func (a *PackAdapter) RetrievePackCheckout(ctx context.Context, purchase domain.Purchase) (domain.PackCheckoutSession, error) {
	if strings.TrimSpace(purchase.StripeCheckoutSessionID) == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: purchase has no checkout session")
	}
	session, err := a.client.V1CheckoutSessions.Retrieve(ctx, purchase.StripeCheckoutSessionID, nil)
	if err != nil {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: retrieve checkout session: %w", err)
	}
	if strings.TrimSpace(session.URL) == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("stripe pack: checkout session has no URL")
	}
	return domain.PackCheckoutSession{URL: session.URL, SessionID: session.ID}, nil
}

func (a *PackAdapter) successURL(purchaseID domain.PurchaseID) string {
	return a.cfg.PublicURL + "/app/credits?checkout=success&purchase=" + url.QueryEscape(string(purchaseID))
}

func (a *PackAdapter) cancelURL() string {
	return a.cfg.PublicURL + "/app/credits?checkout=cancelled"
}

// HandleWebhook verifies the separate pack endpoint signature and normalizes the handled
// event types. Unknown/ignored event types return no event and no error.
func (a *PackAdapter) HandleWebhook(_ context.Context, payload []byte, signature string) (domain.PackPaymentEvent, bool, error) {
	if a.cfg.WebhookSecret == "" {
		return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: webhook secret is not configured")
	}
	event, err := webhook.ConstructEventWithOptions(payload, signature, a.cfg.WebhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil {
		return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: verify webhook: %w", err)
	}
	ev := domain.PackPaymentEvent{
		EventID: event.ID, Type: string(event.Type),
		OccurredAt: time.Unix(event.Created, 0).UTC(),
	}
	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted,
		stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded,
		stripe.EventTypeCheckoutSessionAsyncPaymentFailed,
		stripe.EventTypeCheckoutSessionExpired:
		if event.Data == nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: event has no data")
		}
		var session stripe.CheckoutSession
		if err := json.Unmarshal(event.Data.Raw, &session); err != nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: decode checkout session: %w", err)
		}
		ev.PurchaseID = purchaseIDFromMetadata(session.Metadata)
		ev.SessionID = session.ID
		if session.PaymentIntent != nil {
			ev.PaymentIntentID = session.PaymentIntent.ID
		}
		ev.Paid = session.PaymentStatus == stripe.CheckoutSessionPaymentStatusPaid
		ev.PaymentStatus = string(session.PaymentStatus)
		subtotal := session.AmountSubtotal
		var tax int64
		if session.TotalDetails != nil {
			tax = session.TotalDetails.AmountTax
		}
		total := session.AmountTotal
		ev.AmountSubtotalMinor = &subtotal
		ev.AmountTaxMinor = &tax
		ev.AmountTotalMinor = &total
		ev.Currency = strings.ToUpper(string(session.Currency))
		if session.Invoice != nil {
			ev.InvoiceID = session.Invoice.ID
		}
		if session.PaymentIntent != nil && session.PaymentIntent.LatestCharge != nil {
			ev.ReceiptURL = session.PaymentIntent.LatestCharge.ReceiptURL
		}
		return ev, true, nil
	case stripe.EventTypeChargeRefunded, stripe.EventTypeChargeSucceeded:
		if event.Data == nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: event has no data")
		}
		var charge stripe.Charge
		if err := json.Unmarshal(event.Data.Raw, &charge); err != nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: decode charge: %w", err)
		}
		ev.PurchaseID = purchaseIDFromMetadata(charge.Metadata)
		if charge.PaymentIntent != nil {
			ev.PaymentIntentID = charge.PaymentIntent.ID
		}
		ev.Currency = strings.ToUpper(string(charge.Currency))
		total := charge.Amount
		ev.AmountTotalMinor = &total
		refunded := charge.AmountRefunded
		ev.RefundedAmountMinor = &refunded
		ev.ReceiptURL = charge.ReceiptURL
		if charge.Paid {
			ev.Paid = true
			ev.PaymentStatus = "paid"
		}
		return ev, true, nil
	case stripe.EventTypeChargeDisputeCreated, stripe.EventTypeChargeDisputeClosed:
		if event.Data == nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: event has no data")
		}
		var dispute stripe.Dispute
		if err := json.Unmarshal(event.Data.Raw, &dispute); err != nil {
			return domain.PackPaymentEvent{}, false, fmt.Errorf("stripe pack: decode dispute: %w", err)
		}
		ev.DisputeID = dispute.ID
		ev.DisputeStatus = string(dispute.Status)
		if dispute.PaymentIntent != nil {
			ev.PaymentIntentID = dispute.PaymentIntent.ID
		}
		ev.Currency = strings.ToUpper(string(dispute.Currency))
		amount := dispute.Amount
		ev.AmountTotalMinor = &amount
		return ev, true, nil
	default:
		a.log.Debug("stripe pack: ignoring webhook event", "type", string(event.Type))
		return domain.PackPaymentEvent{}, false, nil
	}
}

func purchaseIDFromMetadata(metadata map[string]string) *domain.PurchaseID {
	if id := strings.TrimSpace(metadata["purchase_id"]); id != "" {
		v := domain.PurchaseID(id)
		return &v
	}
	return nil
}

// InspectPackPayment returns the provider session state for the operator reconciliation
// report. It never mutates credits.
func (a *PackAdapter) InspectPackPayment(ctx context.Context, purchase domain.Purchase) (domain.PackPaymentInspection, error) {
	if strings.TrimSpace(purchase.StripeCheckoutSessionID) == "" {
		return domain.PackPaymentInspection{}, nil
	}
	session, err := a.client.V1CheckoutSessions.Retrieve(ctx, purchase.StripeCheckoutSessionID, nil)
	if err != nil {
		return domain.PackPaymentInspection{}, fmt.Errorf("stripe pack: retrieve checkout session: %w", err)
	}
	out := domain.PackPaymentInspection{
		SessionID:        session.ID,
		PaymentStatus:    string(session.PaymentStatus),
		AmountTotalMinor: session.AmountTotal,
		Currency:         strings.ToUpper(string(session.Currency)),
	}
	paymentIntentID := strings.TrimSpace(purchase.StripePaymentIntentID)
	if session.PaymentIntent != nil && strings.TrimSpace(session.PaymentIntent.ID) != "" {
		paymentIntentID = session.PaymentIntent.ID
	}
	chargeDisputed := false
	if paymentIntentID != "" {
		// Real API responses return payment_intent (and latest_charge) as IDs unless they
		// were explicitly expanded, so reconcile by retrieving each object explicitly.
		paymentIntent, err := a.client.V1PaymentIntents.Retrieve(ctx, paymentIntentID, nil)
		if err != nil {
			return domain.PackPaymentInspection{}, fmt.Errorf("stripe pack: retrieve payment intent: %w", err)
		}
		out.PaymentIntentID = paymentIntent.ID
		chargeID := ""
		if paymentIntent.LatestCharge != nil {
			chargeID = strings.TrimSpace(paymentIntent.LatestCharge.ID)
		}
		if chargeID == "" && session.PaymentIntent != nil && session.PaymentIntent.LatestCharge != nil {
			chargeID = strings.TrimSpace(session.PaymentIntent.LatestCharge.ID)
		}
		if chargeID != "" {
			charge, err := a.client.V1Charges.Retrieve(ctx, chargeID, nil)
			if err != nil {
				return domain.PackPaymentInspection{}, fmt.Errorf("stripe pack: retrieve charge: %w", err)
			}
			out.ReceiptURL = charge.ReceiptURL
			out.RefundedAmountMinor = charge.AmountRefunded
			chargeDisputed = charge.Disputed
		}
		if strings.TrimSpace(purchase.StripeDisputeID) != "" {
			// A locally recorded dispute id is authoritative for this purchase; fetch it
			// directly instead of listing and double-counting the same dispute.
			dispute, err := a.client.V1Disputes.Retrieve(ctx, purchase.StripeDisputeID, nil)
			if err != nil {
				return domain.PackPaymentInspection{}, fmt.Errorf("stripe pack: retrieve dispute: %w", err)
			}
			out.DisputeID = dispute.ID
			out.DisputeStatus = string(dispute.Status)
		} else if chargeDisputed {
			// A missed charge.dispute.created webhook must not reconcile clean. Discover the
			// provider dispute from the charge/payment-intent and surface its current state.
			params := &stripe.DisputeListParams{}
			if paymentIntentID != "" {
				params.PaymentIntent = stripe.String(paymentIntentID)
			} else if chargeID != "" {
				params.Charge = stripe.String(chargeID)
			}
			var latest *stripe.Dispute
			for dispute, err := range a.client.V1Disputes.List(ctx, params).All(ctx) {
				if err != nil {
					return domain.PackPaymentInspection{}, fmt.Errorf("stripe pack: list disputes: %w", err)
				}
				if dispute != nil && (latest == nil || dispute.Created > latest.Created) {
					latest = dispute
				}
			}
			if latest != nil {
				out.DisputeID = latest.ID
				out.DisputeStatus = string(latest.Status)
			} else {
				// The charge is marked disputed but the list returned no dispute; surface
				// the disputed state so reconciliation does not silently pass.
				out.DisputeStatus = "disputed"
			}
		}
	}
	if session.Invoice != nil {
		out.InvoiceID = session.Invoice.ID
	}
	return out, nil
}
