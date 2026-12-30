package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// CallPackPayments is the separate call-pack payment port. Stripe types stay in the
// adapter; the legacy ports.Payments order checkout contract is untouched.
type CallPackPayments interface {
	CreatePackCheckout(ctx context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error)
	RetrievePackCheckout(ctx context.Context, purchase domain.Purchase) (domain.PackCheckoutSession, error)
	// HandleWebhook verifies the pack endpoint signature and returns zero or one
	// normalized event. Unknown/ignored event types return no event and no error.
	HandleWebhook(ctx context.Context, payload []byte, signature string) (domain.PackPaymentEvent, bool, error)
}

// PackPaymentReconciler is the optional provider read seam for the operator
// reconciliation report. It never mutates credits.
type PackPaymentReconciler interface {
	InspectPackPayment(ctx context.Context, purchase domain.Purchase) (domain.PackPaymentInspection, error)
}

// CallPackRefunds is the separate provider refund execution port. It is only called by the
// explicit operator withdrawal-refund action for an approved request; approval alone never
// calls it and no automatic refund path exists.
type CallPackRefunds interface {
	CreatePackRefund(ctx context.Context, in domain.PackRefundInput) (domain.PackRefundResult, error)
}

// CreditStore persists purchases, credit lots, the append-only ledger, reservations and
// processed Stripe events. WithUserLock serializes all credit writes for one user and
// hands the callback a transaction-scoped view so the core service can enforce the exact
// ledger/expiry rules atomically.
type CreditStore interface {
	GetPurchase(ctx context.Context, userID domain.UserID, id domain.PurchaseID) (domain.Purchase, error)
	GetPurchaseByID(ctx context.Context, id domain.PurchaseID) (domain.Purchase, error)
	GetPurchaseByIdempotencyKey(ctx context.Context, userID domain.UserID, key string) (domain.Purchase, error)
	GetPurchaseBySessionID(ctx context.Context, sessionID string) (domain.Purchase, error)
	GetPurchaseByPaymentIntentID(ctx context.Context, paymentIntentID string) (domain.Purchase, error)
	ListPurchases(ctx context.Context, userID domain.UserID) ([]domain.Purchase, error)
	ListAllPurchases(ctx context.Context) ([]domain.Purchase, error)
	ListAllLots(ctx context.Context) ([]domain.CreditLot, error)
	ListAllLedger(ctx context.Context) ([]domain.CreditLedgerEntry, error)
	GetReservation(ctx context.Context, userID domain.UserID, id domain.CreditReservationID) (domain.CreditReservation, error)
	GetStripeEvent(ctx context.Context, eventID string) (domain.ProcessedStripeEvent, bool, error)
	ListUserIDsWithDueLots(ctx context.Context, now time.Time) ([]domain.UserID, error)

	GetWithdrawalRequest(ctx context.Context, userID domain.UserID, id domain.WithdrawalRequestID) (domain.WithdrawalRequest, error)
	ListWithdrawalRequests(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequest, error)
	ListAllWithdrawalRequests(ctx context.Context) ([]domain.WithdrawalRequest, error)
	ListWithdrawalEvents(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequestEvent, error)
	ListProviderRefundRecords(ctx context.Context, userID domain.UserID) ([]domain.ProviderRefundRecord, error)
	ListAllProviderRefundRecords(ctx context.Context) ([]domain.ProviderRefundRecord, error)
	ListWithdrawalRefundAttempts(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRefundAttempt, error)
	ListAllWithdrawalRefundAttempts(ctx context.Context) ([]domain.WithdrawalRefundAttempt, error)

	WithUserLock(ctx context.Context, userID domain.UserID, fn func(CreditTx) error) error

	// RedeemPromo is the single customer promo-redemption transaction. The store locks
	// the user then the promo row, checks replay/expiry/exhaustion, claims the total slot,
	// calls Build for the core-owned grant rows, inserts lot/ledger/activation/audit, and
	// commits or rolls the whole thing back.
	RedeemPromo(ctx context.Context, in PromoRedemptionRequest) (PromoRedemptionResult, error)
}

// PromoRedemptionPlan is the complete core-constructed row set for one successful
// activation. The core builds it inside the locked transaction at the service instant.
type PromoRedemptionPlan struct {
	Lot        domain.CreditLot
	Ledger     domain.CreditLedgerEntry
	Activation domain.PromoCodeActivation
	Audit      domain.OperatorAuditEvent
}

// PromoRedemptionRequest is one validated customer redemption. Code is already canonical.
type PromoRedemptionRequest struct {
	UserID domain.UserID
	Code   string
	// Now is the service clock read after the user and promo locks are held.
	Now func() time.Time
	// Build runs after the slot is claimed and returns the global-market promo lot, its
	// grant ledger entry, the activation row and the fixed audit row.
	Build func(now time.Time, promo domain.PromoCode) (PromoRedemptionPlan, error)
}

// PromoRedemptionResult reports the immutable promo and the committed grant plan.
type PromoRedemptionResult struct {
	Promo domain.PromoCode
	Plan  PromoRedemptionPlan
}

// CreditTx is the transaction-scoped credit store view used inside WithUserLock. All
// methods operate for the locked user; another user's records are ErrNotFound.
type CreditTx interface {
	GetPurchase(id domain.PurchaseID) (domain.Purchase, error)
	FindPurchaseByIdempotencyKey(userID domain.UserID, key string) (domain.Purchase, bool, error)
	ListPurchases(userID domain.UserID) ([]domain.Purchase, error)
	InsertPurchase(p domain.Purchase) error
	UpdatePurchase(p domain.Purchase) error
	FindPurchaseBySessionID(sessionID string) (domain.Purchase, bool, error)
	FindPurchaseByPaymentIntentID(paymentIntentID string) (domain.Purchase, bool, error)

	GetLot(id domain.CreditLotID) (domain.CreditLot, error)
	FindLotByPurchaseID(purchaseID domain.PurchaseID) (domain.CreditLot, bool, error)
	ListLots(userID domain.UserID) ([]domain.CreditLot, error)
	InsertLot(lot domain.CreditLot) error

	ListLedger(userID domain.UserID) ([]domain.CreditLedgerEntry, error)
	FindLedgerByIdempotencyKey(key string) (domain.CreditLedgerEntry, bool, error)
	InsertLedger(entry domain.CreditLedgerEntry) error

	GetReservation(id domain.CreditReservationID) (domain.CreditReservation, error)
	FindReservationByIdempotencyKey(userID domain.UserID, key string) (domain.CreditReservation, bool, error)
	ListReservations(userID domain.UserID) ([]domain.CreditReservation, error)
	InsertReservation(r domain.CreditReservation) error
	UpdateReservation(r domain.CreditReservation) error

	FindStripeEvent(eventID string) (domain.ProcessedStripeEvent, bool, error)
	InsertStripeEvent(event domain.ProcessedStripeEvent) error

	GetWithdrawalRequest(id domain.WithdrawalRequestID) (domain.WithdrawalRequest, error)
	FindWithdrawalRequestByIdempotencyKey(userID domain.UserID, key string) (domain.WithdrawalRequest, bool, error)
	ListWithdrawalRequests(userID domain.UserID) ([]domain.WithdrawalRequest, error)
	ListWithdrawalEvents(userID domain.UserID) ([]domain.WithdrawalRequestEvent, error)
	FindWithdrawalEventByIdempotencyKey(key string) (domain.WithdrawalRequestEvent, bool, error)
	InsertWithdrawalRequest(r domain.WithdrawalRequest) error
	UpdateWithdrawalRequest(r domain.WithdrawalRequest) error
	InsertWithdrawalRequestEvent(e domain.WithdrawalRequestEvent) error

	ListProviderRefundRecords(userID domain.UserID) ([]domain.ProviderRefundRecord, error)
	FindProviderRefundByProviderID(providerRefundID string) (domain.ProviderRefundRecord, bool, error)
	InsertProviderRefundRecord(r domain.ProviderRefundRecord) error
	UpdateProviderRefundRecord(r domain.ProviderRefundRecord) error

	ListWithdrawalRefundAttempts(userID domain.UserID) ([]domain.WithdrawalRefundAttempt, error)
	FindWithdrawalRefundAttemptByProviderKey(key string) (domain.WithdrawalRefundAttempt, bool, error)
	InsertWithdrawalRefundAttempt(a domain.WithdrawalRefundAttempt) error
	UpdateWithdrawalRefundAttempt(a domain.WithdrawalRefundAttempt) error
}
