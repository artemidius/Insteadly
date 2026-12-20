package domain

import "time"

// WithdrawalStatus is the lifecycle of one owner-scoped consumer withdrawal request.
// The hold is an availability flag: active statuses block new reservations for the
// purchase's credit lot but never change the append-only credit ledger by themselves.
type WithdrawalStatus string

const (
	WithdrawalReceived       WithdrawalStatus = "received"
	WithdrawalUnderReview    WithdrawalStatus = "under_review"
	WithdrawalManualReview   WithdrawalStatus = "manual_review"
	WithdrawalApproved       WithdrawalStatus = "approved"
	WithdrawalRefunded       WithdrawalStatus = "refunded"
	WithdrawalClosedNoRefund WithdrawalStatus = "closed_no_refund"
	WithdrawalRejected       WithdrawalStatus = "rejected"
)

// Active reports whether the request holds the purchase's unused credits.
func (s WithdrawalStatus) Active() bool {
	switch s {
	case WithdrawalReceived, WithdrawalUnderReview, WithdrawalManualReview, WithdrawalApproved:
		return true
	}
	return false
}

// Terminal reports whether the request is closed.
func (s WithdrawalStatus) Terminal() bool {
	return s == WithdrawalRefunded || s == WithdrawalClosedNoRefund || s == WithdrawalRejected
}

// WithdrawalSource is the channel through which the request reached the operator.
type WithdrawalSource string

const (
	WithdrawalSourceAccount WithdrawalSource = "account"
	WithdrawalSourceEmail   WithdrawalSource = "email"
	WithdrawalSourcePost    WithdrawalSource = "post"
)

// WithdrawalRequest is the owner-scoped request/receipt. Calculated amounts are stored
// as a proposal until an explicit operator approval fixes them; a provider-confirmed
// success is recorded separately in ProviderRefundRecord.
type WithdrawalRequest struct {
	ID                 WithdrawalRequestID
	UserID             UserID
	PurchaseID         PurchaseID
	ReceiptReference   string
	Source             WithdrawalSource
	SourceEvidence     string
	Status             WithdrawalStatus
	IdempotencyKey     string
	PolicyVersion      string
	TermsVersion       string
	CalculationVersion string
	Currency           string
	GrantedCredits     int
	UnusedCredits      int
	ConsumedCredits    int
	ExpiredCredits     int
	CapturedGrossMinor int64
	PriorRefundedMinor int64
	RefundAmountMinor  int64
	RequestedAt        time.Time
	ApprovedAt         *time.Time
	ClosedAt           *time.Time
	LastActor          string
	LastReason         string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// WithdrawalRequestEvent is one append-only audit/event row. It holds no card or health
// data; actor/action/reason are internal audit fields.
type WithdrawalRequestEvent struct {
	ID             WithdrawalRequestEventID
	RequestID      WithdrawalRequestID
	UserID         UserID
	Actor          string
	ActorKind      string // owner | operator | system
	Action         string
	Reason         string
	IdempotencyKey string // operator decision replay fence; empty for owner/provider events
	CreatedAt      time.Time
}

// ProviderRefundRecord is one individual provider refund, separate from the cumulative
// purchases.refunded_amount_minor. PR2 stores it only; PR3 records provider-confirmed
// results through the withdrawal service.
type ProviderRefundRecord struct {
	ID                ProviderRefundRecordID
	RequestID         WithdrawalRequestID
	PurchaseID        PurchaseID
	UserID            UserID
	Provider          string
	ProviderRefundID  string
	AmountMinor       int64
	Currency          string
	Status            string // pending | succeeded | failed | canceled
	ProviderCreatedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}
