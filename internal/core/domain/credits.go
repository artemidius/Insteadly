package domain

import "time"

// PaymentMode is the explicit payment mode of a purchase and its checkout. Disabled means
// no pack checkout is configured; test and live are the only stamped purchase modes.
type PaymentMode string

const (
	PaymentModeDisabled PaymentMode = "disabled"
	PaymentModeTest     PaymentMode = "test"
	PaymentModeLive     PaymentMode = "live"
)

// CheckoutEnabled reports whether the mode permits pack checkout.
func (m PaymentMode) CheckoutEnabled() bool {
	return m == PaymentModeTest || m == PaymentModeLive
}

// Stamped reports whether the mode can be stored on a purchase.
func (m PaymentMode) Stamped() bool {
	return m == PaymentModeTest || m == PaymentModeLive
}

// PurchaseStatus is the money lifecycle of one call-pack purchase. Credit entitlement is
// separate: only a validated paid event creates the purchase's single credit lot.
type PurchaseStatus string

const (
	PurchaseCheckoutPending   PurchaseStatus = "checkout_pending"
	PurchasePaid              PurchaseStatus = "paid"
	PurchasePaymentFailed     PurchaseStatus = "payment_failed"
	PurchaseExpired           PurchaseStatus = "expired"
	PurchasePartiallyRefunded PurchaseStatus = "partially_refunded"
	PurchaseRefunded          PurchaseStatus = "refunded"
	PurchaseChargebackOpen    PurchaseStatus = "chargeback_open"
	PurchaseChargebackWon     PurchaseStatus = "chargeback_won"
	PurchaseChargebackLost    PurchaseStatus = "chargeback_lost"
	PurchaseNeedsReview       PurchaseStatus = "needs_review"
)

// Purchase is the immutable offer/market snapshot plus Stripe references and money state.
// Stripe identifiers and internal operator fields are never serialized to owner clients.
type Purchase struct {
	ID                      PurchaseID
	UserID                  UserID
	OfferID                 string
	OfferVersion            string
	MarketID                string
	MarketTimezone          string
	Mode                    PaymentMode
	Credits                 int
	ValidityMonths          int
	PriceMinor              int64
	Currency                string
	TaxTreatment            TaxTreatment
	StripePriceID           string
	StripeCheckoutSessionID string
	StripePaymentIntentID   string
	StripeReceiptURL        string
	StripeInvoiceID         string
	StripeInvoiceURL        string
	StripeDisputeID         string
	StripeDisputeStatus     string
	Status                  PurchaseStatus
	AmountSubtotalMinor     *int64
	AmountTaxMinor          *int64
	AmountTotalMinor        *int64
	RefundedAmountMinor     int64
	IdempotencyKey          string
	PaidAt                  *time.Time
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// CreditLotSource distinguishes a purchased lot from an operator/pilot grant and a
// promo-code grant.
type CreditLotSource string

const (
	CreditLotPurchase   CreditLotSource = "purchase"
	CreditLotAdminGrant CreditLotSource = "admin_grant"
	CreditLotPromo      CreditLotSource = "promo"
)

// Promo credits are global across markets. The reserved sentinel is the only global
// market representation; purchased and admin-granted lots stay market/timezone scoped.
const (
	PromoGlobalMarketID       = "*"
	PromoGlobalMarketTimezone = "UTC"
)

// CreditLotEligibleForMarket is the single eligibility rule for a request market: a
// market-scoped lot matches its own market, and a global promo lot matches every market.
func CreditLotEligibleForMarket(lot CreditLot, requestMarketID string) bool {
	if requestMarketID == "" {
		return false
	}
	if lot.MarketID == requestMarketID {
		return true
	}
	return lot.MarketID == PromoGlobalMarketID && lot.MarketTimezone == PromoGlobalMarketTimezone
}

// CreditLot is one expiring grant of credits. Purchase lots have exactly one purchase;
// admin grants have an explicit expiry, actor and reason.
type CreditLot struct {
	ID             CreditLotID
	UserID         UserID
	PurchaseID     *PurchaseID
	Source         CreditLotSource
	OfferID        string
	OfferVersion   string
	MarketID       string
	MarketTimezone string
	CreditsGranted int
	ExpiresAt      time.Time // exclusive UTC
	GrantedBy      string
	GrantReason    string
	CreatedAt      time.Time
}

// CreditLedgerKind identifies the append-only ledger effect.
type CreditLedgerKind string

const (
	CreditGrant      CreditLedgerKind = "grant"
	CreditReserve    CreditLedgerKind = "reserve"
	CreditConsume    CreditLedgerKind = "consume"
	CreditRelease    CreditLedgerKind = "release"
	CreditExpire     CreditLedgerKind = "expire"
	CreditRefund     CreditLedgerKind = "refund"
	CreditAdjustment CreditLedgerKind = "adjustment"
)

// CreditLedgerEntry is one append-only ledger row. Actor, Reason and provider references
// are internal audit fields and are not part of the owner ledger projection.
type CreditLedgerEntry struct {
	ID             CreditLedgerEntryID
	UserID         UserID
	LotID          CreditLotID
	PurchaseID     *PurchaseID
	ReservationID  *CreditReservationID
	RequestID      *CallRequestID
	CallID         *CallID
	Kind           CreditLedgerKind
	Credits        int // positive except adjustment, which is signed
	Actor          string
	Reason         string
	IdempotencyKey string
	CreatedAt      time.Time
}

// CreditReservation states. A reserved credit stays consumable by its reservation even
// after the lot expires; a released credit never becomes available again after expiry.
const (
	ReservationReserved = "reserved"
	ReservationConsumed = "consumed"
	ReservationReleased = "released"
)

// CreditReservation reserves one credit of a lot for a confirmed call request.
type CreditReservation struct {
	ID             CreditReservationID
	UserID         UserID
	LotID          CreditLotID
	RequestID      CallRequestID
	CallID         *CallID
	Credits        int
	State          string
	IdempotencyKey string
	ReservedAt     time.Time
	ConsumedAt     *time.Time
	ReleasedAt     *time.Time
	ReleaseReason  string
}

// CreditLotBalance is a derived per-lot view after expiry/refund enforcement. Granted is
// the original grant; Available and Reserved are computed from the ledger and lot state.
type CreditLotBalance struct {
	Lot            CreditLot
	CreditsGranted int
	Available      int
	Reserved       int
	Held           int
	State          string // active | expired | refunded | voided
}

// CreditBalance is the derived owner balance.
type CreditBalance struct {
	Available int
	Reserved  int
	Held      int
	Lots      []CreditLotBalance
}

// ProcessedStripeEvent records the Stripe event id fence. It stores no payload or card
// data; the purchase/lot unique constraints remain the grant fence.
type ProcessedStripeEvent struct {
	EventID     string
	Type        string
	PurchaseID  *PurchaseID
	Outcome     string
	ProcessedAt time.Time
}

// PackCheckoutInput is the provider-agnostic input to create a one-time pack Checkout
// Session. The price id and all amounts come from the server catalogue.
type PackCheckoutInput struct {
	Purchase Purchase
	PriceID  string
}

// PackCheckoutSession is the normalized provider response: a hosted URL and session id.
type PackCheckoutSession struct {
	URL       string
	SessionID string
}

// PackRefundInput is the server-derived request to refund an approved withdrawal against
// the purchase's stored PaymentIntent. The amount and currency come from the approved
// request, never from a client, and the adapter derives the provider idempotency key and
// metadata from the withdrawal request id.
type PackRefundInput struct {
	Purchase               Purchase
	WithdrawalRequestID    WithdrawalRequestID
	AttemptID              WithdrawalRefundAttemptID
	ProviderIdempotencyKey string
	AmountMinor            int64
	Currency               string
}

// PackRefundResult is the normalized provider refund result. Status is one of pending,
// succeeded, failed or canceled; the adapter maps provider-specific intermediate states
// that need no customer action to pending.
type PackRefundResult struct {
	RefundID    string
	AmountMinor int64
	Currency    string
	Status      string
	CreatedAt   *time.Time
}

// PackPaymentEvent is the normalized, non-card pack webhook event. It never carries card
// numbers, CVC, billing details or raw provider payloads.
type PackPaymentEvent struct {
	EventID             string
	Type                string
	PurchaseID          *PurchaseID
	SessionID           string
	PaymentIntentID     string
	Paid                bool
	PaymentStatus       string
	AmountSubtotalMinor *int64
	AmountTaxMinor      *int64
	AmountTotalMinor    *int64
	Currency            string
	RefundedAmountMinor *int64
	DisputeID           string
	DisputeStatus       string
	ReceiptURL          string
	InvoiceID           string
	InvoiceURL          string
	// Individual refund fields, populated by refund.created/updated/failed events.
	ProviderRefundID          string
	ProviderRefundStatus      string
	ProviderRefundAmountMinor *int64
	WithdrawalRequestID       *WithdrawalRequestID
	WithdrawalRefundAttemptID *WithdrawalRefundAttemptID
	OccurredAt                time.Time
}

// PackPaymentInspection is the normalized provider state used by the operator
// reconciliation report. It contains no card or customer data.
type PackPaymentInspection struct {
	SessionID           string
	PaymentIntentID     string
	PaymentStatus       string
	AmountTotalMinor    int64
	Currency            string
	RefundedAmountMinor int64
	DisputeID           string
	DisputeStatus       string
	InvoiceID           string
	InvoiceURL          string
	ReceiptURL          string
	Refunds             []PackRefundInspection
}

// PackRefundInspection is one provider refund listed for a purchase. It is read-only
// reconciliation data and contains no card or customer data.
type PackRefundInspection struct {
	RefundID                  string
	WithdrawalRequestID       *WithdrawalRequestID
	WithdrawalRefundAttemptID *WithdrawalRefundAttemptID
	AmountMinor               int64
	Currency                  string
	Status                    string
	CreatedAt                 *time.Time
}
