package stripe

import (
	"context"
	"fmt"
	"sort"
	"strings"

	stripe "github.com/stripe/stripe-go/v87"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func (a *PackAdapter) livemodeMatches(live bool) bool {
	return live == (a.cfg.Mode == domain.PaymentModeLive)
}

// validateLivePrice checks the configured server Price and its Product before any live
// Checkout is created. The persisted purchase snapshot is the expected catalogue fact, so
// a wrong amount, currency, recurring Price or tax behaviour fails rather than charging.
func (a *PackAdapter) validateLivePrice(ctx context.Context, purchase domain.Purchase, priceID string) error {
	if a.cfg.Mode != domain.PaymentModeLive {
		return nil
	}
	if strings.TrimSpace(priceID) != strings.TrimSpace(purchase.StripePriceID) {
		return fmt.Errorf("stripe pack: checkout price does not match the purchase snapshot")
	}
	price, err := a.client.V1Prices.Retrieve(ctx, priceID, nil)
	if err != nil {
		return fmt.Errorf("stripe pack: retrieve live price: %w", err)
	}
	if !price.Livemode {
		return fmt.Errorf("stripe pack: live price is not in live mode")
	}
	if !price.Active {
		return fmt.Errorf("stripe pack: live price is inactive")
	}
	if price.Type != stripe.PriceTypeOneTime || price.Recurring != nil {
		return fmt.Errorf("stripe pack: live price must be one-time")
	}
	if price.BillingScheme != stripe.PriceBillingSchemePerUnit {
		return fmt.Errorf("stripe pack: live price must be per_unit")
	}
	if !strings.EqualFold(string(price.Currency), purchase.Currency) {
		return fmt.Errorf("stripe pack: live price currency does not match the catalogue")
	}
	if price.UnitAmount != purchase.PriceMinor {
		return fmt.Errorf("stripe pack: live price amount does not match the catalogue")
	}
	if string(price.TaxBehavior) != string(a.cfg.TaxTreatment) {
		return fmt.Errorf("stripe pack: live price tax behaviour does not match the configured tax treatment")
	}
	if price.Product == nil || strings.TrimSpace(price.Product.ID) == "" {
		return fmt.Errorf("stripe pack: live price has no product")
	}
	product, err := a.client.V1Products.Retrieve(ctx, price.Product.ID, nil)
	if err != nil {
		return fmt.Errorf("stripe pack: retrieve live product: %w", err)
	}
	if !product.Livemode {
		return fmt.Errorf("stripe pack: live product is not in live mode")
	}
	if !product.Active {
		return fmt.Errorf("stripe pack: live product is inactive")
	}
	productTaxCode := ""
	if product.TaxCode != nil {
		productTaxCode = strings.TrimSpace(product.TaxCode.ID)
	}
	if a.cfg.ProductTaxCode != "" && productTaxCode != a.cfg.ProductTaxCode {
		return fmt.Errorf("stripe pack: live product tax code does not match the approved tax code")
	}
	if a.cfg.AutomaticTax && productTaxCode == "" {
		return fmt.Errorf("stripe pack: live product requires an approved tax code when automatic tax is enabled")
	}
	return nil
}

// LivePriceReadiness is one expected live Price binding check.
type LivePriceReadiness struct {
	OfferID        string `json:"offer_id"`
	LiveMode       bool   `json:"live_mode"`
	Active         bool   `json:"active"`
	OneTime        bool   `json:"one_time"`
	Currency       bool   `json:"currency"`
	Amount         bool   `json:"amount"`
	TaxBehavior    bool   `json:"tax_behavior"`
	Product        bool   `json:"product"`
	ProductTaxCode bool   `json:"product_tax_code"`
	OK             bool   `json:"ok"`
}

type LiveWebhookReadiness struct {
	URL             string   `json:"url"`
	Found           bool     `json:"found"`
	LiveMode        bool     `json:"live_mode"`
	Status          string   `json:"status"`
	EventsOK        bool     `json:"events_ok"`
	MissingEvents   []string `json:"missing_events,omitempty"`
	SubscribedCount int      `json:"subscribed_count"`
}

type LiveTaxReadiness struct {
	Checked            bool     `json:"checked"`
	LiveMode           bool     `json:"live_mode"`
	Status             string   `json:"status"`
	Provider           string   `json:"provider"`
	DefaultTaxBehavior string   `json:"default_tax_behavior"`
	DefaultTaxCode     string   `json:"default_tax_code"`
	HeadOfficeCountry  string   `json:"head_office_country"`
	Registrations      []string `json:"registrations,omitempty"`
}

type LiveReceiptReadiness struct {
	Checked                       bool   `json:"checked"`
	Country                       string `json:"country"`
	DefaultCurrency               string `json:"default_currency"`
	ChargesEnabled                bool   `json:"charges_enabled"`
	PayoutsEnabled                bool   `json:"payouts_enabled"`
	DetailsSubmitted              bool   `json:"details_submitted"`
	InvoiceHostedPaymentMethodSet string `json:"invoice_hosted_payment_method_save"`
	DefaultAccountTaxIDCount      int    `json:"default_account_tax_id_count"`
}

// LiveReadiness is the read-only live provider report. Presence of tax/receipt settings
// is observed, never treated as legal, tax or accountant approval.
type LiveReadiness struct {
	KeyLiveModeVerified bool                 `json:"key_live_mode_verified"`
	Prices              []LivePriceReadiness `json:"prices"`
	Webhook             LiveWebhookReadiness `json:"webhook"`
	Tax                 LiveTaxReadiness     `json:"tax"`
	Receipts            LiveReceiptReadiness `json:"receipts"`
	Issues              []string             `json:"issues,omitempty"`
	Ready               bool                 `json:"ready"`
}

var livePackWebhookEvents = []string{
	string(stripe.EventTypeCheckoutSessionCompleted),
	string(stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded),
	string(stripe.EventTypeCheckoutSessionAsyncPaymentFailed),
	string(stripe.EventTypeCheckoutSessionExpired),
	string(stripe.EventTypeChargeSucceeded),
	string(stripe.EventTypeChargeRefunded),
	string(stripe.EventTypeChargeDisputeCreated),
	string(stripe.EventTypeChargeDisputeClosed),
	string(stripe.EventTypeRefundCreated),
	string(stripe.EventTypeRefundUpdated),
	string(stripe.EventTypeRefundFailed),
}

// CheckLiveReadiness performs read-only provider inspection for the three live Price
// bindings and the configured live webhook endpoint. It never creates a charge, refund,
// Price, tax setting or webhook and never writes to Stripe.
func (a *PackAdapter) CheckLiveReadiness(ctx context.Context, packs []domain.PackOffer) (LiveReadiness, error) {
	if a.cfg.Mode != domain.PaymentModeLive {
		return LiveReadiness{}, fmt.Errorf("stripe pack: live readiness requires a live adapter")
	}
	out := LiveReadiness{Prices: make([]LivePriceReadiness, 0, len(packs))}
	addIssue := func(format string, args ...any) {
		out.Issues = append(out.Issues, fmt.Sprintf(format, args...))
	}
	expected := map[string]bool{"calls-5": true, "calls-10": true, "calls-20": true}
	seen := make(map[string]bool, len(packs))
	for _, pack := range packs {
		if !expected[pack.OfferID] || seen[pack.OfferID] {
			addIssue("unexpected live pack offer %q", pack.OfferID)
			continue
		}
		seen[pack.OfferID] = true
		if pack.StripePriceID == nil || strings.TrimSpace(*pack.StripePriceID) == "" {
			addIssue("live pack %s has no Price binding", pack.OfferID)
			continue
		}
		if pack.TaxTreatment != a.cfg.TaxTreatment {
			addIssue("live pack %s tax treatment does not match the configured treatment", pack.OfferID)
		}
		entry := LivePriceReadiness{OfferID: pack.OfferID}
		price, err := a.client.V1Prices.Retrieve(ctx, *pack.StripePriceID, nil)
		if err != nil {
			addIssue("price %s: %v", pack.OfferID, err)
			out.Prices = append(out.Prices, entry)
			continue
		}
		entry.LiveMode = price.Livemode
		entry.Active = price.Active
		entry.OneTime = price.Type == stripe.PriceTypeOneTime && price.Recurring == nil
		entry.Currency = strings.EqualFold(string(price.Currency), pack.Currency)
		entry.Amount = price.UnitAmount == pack.PriceMinor && price.BillingScheme == stripe.PriceBillingSchemePerUnit
		entry.TaxBehavior = string(price.TaxBehavior) == string(a.cfg.TaxTreatment)
		if entry.LiveMode {
			out.KeyLiveModeVerified = true
		}
		if !entry.LiveMode {
			addIssue("price %s is not in live mode", pack.OfferID)
		}
		if !entry.Active || !entry.OneTime || !entry.Currency || !entry.Amount || !entry.TaxBehavior {
			addIssue("price %s does not match the catalogue/tax contract", pack.OfferID)
		}
		if price.Product == nil || strings.TrimSpace(price.Product.ID) == "" {
			addIssue("price %s has no product", pack.OfferID)
		} else {
			product, err := a.client.V1Products.Retrieve(ctx, price.Product.ID, nil)
			if err != nil {
				addIssue("product for %s: %v", pack.OfferID, err)
			} else {
				productTaxCode := ""
				if product.TaxCode != nil {
					productTaxCode = strings.TrimSpace(product.TaxCode.ID)
				}
				entry.Product = product.Livemode && product.Active
				entry.ProductTaxCode = a.cfg.ProductTaxCode == "" || productTaxCode == a.cfg.ProductTaxCode
				if a.cfg.AutomaticTax && productTaxCode == "" {
					entry.ProductTaxCode = false
				}
				if !entry.Product {
					addIssue("product for %s is not an active live product", pack.OfferID)
				}
				if !entry.ProductTaxCode {
					addIssue("product for %s does not match the approved tax code", pack.OfferID)
				}
			}
		}
		entry.OK = entry.LiveMode && entry.Active && entry.OneTime && entry.Currency && entry.Amount &&
			entry.TaxBehavior && entry.Product && entry.ProductTaxCode
		out.Prices = append(out.Prices, entry)
	}
	for offerID := range expected {
		if !seen[offerID] {
			addIssue("live pack %s is missing from the catalogue", offerID)
		}
	}
	if !out.KeyLiveModeVerified {
		addIssue("no live-mode Price confirmed the live key")
	}

	// Webhook endpoint and event subscription.
	out.Webhook.URL = a.cfg.PublicURL + "/webhooks/payments/stripe/credits"
	var endpoints []*stripe.WebhookEndpoint
	for endpoint, err := range a.client.V1WebhookEndpoints.List(ctx, nil).All(ctx) {
		if err != nil {
			addIssue("webhook endpoints: %v", err)
			break
		}
		if endpoint != nil {
			endpoints = append(endpoints, endpoint)
		}
	}
	var found *stripe.WebhookEndpoint
	for _, endpoint := range endpoints {
		if endpoint.URL == out.Webhook.URL {
			if found == nil || (endpoint.Livemode && !found.Livemode) {
				found = endpoint
			}
		}
	}
	if found == nil {
		addIssue("live webhook endpoint %s is not configured", out.Webhook.URL)
	} else {
		out.Webhook.Found = true
		out.Webhook.LiveMode = found.Livemode
		out.Webhook.Status = found.Status
		out.Webhook.SubscribedCount = len(found.EnabledEvents)
		all := false
		subscribed := make(map[string]bool, len(found.EnabledEvents))
		for _, event := range found.EnabledEvents {
			if event == "*" {
				all = true
			}
			subscribed[event] = true
		}
		for _, event := range livePackWebhookEvents {
			if !all && !subscribed[event] {
				out.Webhook.MissingEvents = append(out.Webhook.MissingEvents, event)
			}
		}
		out.Webhook.EventsOK = len(out.Webhook.MissingEvents) == 0
		if !out.Webhook.LiveMode {
			addIssue("pack webhook endpoint is not in live mode")
		}
		if found.Status != "enabled" {
			addIssue("pack webhook endpoint status is %q", found.Status)
		}
		if !out.Webhook.EventsOK {
			addIssue("pack webhook endpoint is missing events: %s", strings.Join(out.Webhook.MissingEvents, ", "))
		}
	}

	// Account tax registrations/settings are reported for the accountant; presence is not
	// approval and does not turn on tax.
	if settings, err := a.client.V1TaxSettings.Retrieve(ctx, nil); err != nil {
		addIssue("tax settings: %v", err)
	} else {
		out.Tax.Checked = true
		out.Tax.LiveMode = settings.Livemode
		out.Tax.Status = string(settings.Status)
		if settings.Defaults != nil {
			out.Tax.Provider = string(settings.Defaults.Provider)
			out.Tax.DefaultTaxBehavior = string(settings.Defaults.TaxBehavior)
			out.Tax.DefaultTaxCode = settings.Defaults.TaxCode
		}
		if settings.HeadOffice != nil && settings.HeadOffice.Address != nil {
			out.Tax.HeadOfficeCountry = settings.HeadOffice.Address.Country
		}
		if !settings.Livemode {
			addIssue("tax settings are not in live mode")
		}
		if a.cfg.AutomaticTax && settings.Status != stripe.TaxSettingsStatusActive {
			addIssue("Stripe Tax is enabled in config but tax settings status is %q", settings.Status)
		}
		var registrations []string
		for registration, err := range a.client.V1TaxRegistrations.List(ctx, nil).All(ctx) {
			if err != nil {
				addIssue("tax registrations: %v", err)
				break
			}
			if registration != nil {
				registrations = append(registrations, registration.Country+":"+string(registration.Status))
			}
		}
		sort.Strings(registrations)
		out.Tax.Registrations = registrations
	}

	// Account-level receipt/invoice settings. This is a report, not legal/accountant
	// approval of the invoice format or business details.
	if account, err := a.client.V1Accounts.Retrieve(ctx, nil); err != nil {
		addIssue("account receipt settings: %v", err)
	} else {
		out.Receipts.Checked = true
		out.Receipts.Country = account.Country
		out.Receipts.DefaultCurrency = string(account.DefaultCurrency)
		out.Receipts.ChargesEnabled = account.ChargesEnabled
		out.Receipts.PayoutsEnabled = account.PayoutsEnabled
		out.Receipts.DetailsSubmitted = account.DetailsSubmitted
		if account.Settings != nil && account.Settings.Invoices != nil {
			out.Receipts.InvoiceHostedPaymentMethodSet = string(account.Settings.Invoices.HostedPaymentMethodSave)
			out.Receipts.DefaultAccountTaxIDCount = len(account.Settings.Invoices.DefaultAccountTaxIDs)
		}
		if !account.ChargesEnabled || !account.DetailsSubmitted {
			addIssue("Stripe account is not fully verified for charges")
		}
	}

	out.Ready = len(out.Issues) == 0
	return out, nil
}
