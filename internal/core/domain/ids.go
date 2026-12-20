package domain

import (
	"crypto/rand"
	"encoding/hex"
)

// OrderID identifies an order; CallID identifies one call attempt.
type OrderID string

// CallID identifies a single call attempt for an order.
type CallID string

// NewOrderID returns a fresh random order identifier (32 lowercase hex chars).
func NewOrderID() OrderID { return OrderID(newID()) }

// NewCallID returns a fresh random call identifier (32 lowercase hex chars).
func NewCallID() CallID { return CallID(newID()) }

// newID returns 16 random bytes as lowercase hex (32 chars).
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failure is unrecoverable
	}
	return hex.EncodeToString(b)
}

// Purchase, credit-lot, ledger and reservation identifiers.
type PurchaseID string
type CreditLotID string
type CreditLedgerEntryID string
type CreditReservationID string

// NewPurchaseID returns a fresh random purchase identifier.
func NewPurchaseID() PurchaseID { return PurchaseID(newID()) }

// NewCreditLotID returns a fresh random credit-lot identifier.
func NewCreditLotID() CreditLotID { return CreditLotID(newID()) }

// NewCreditLedgerEntryID returns a fresh random ledger-entry identifier.
func NewCreditLedgerEntryID() CreditLedgerEntryID { return CreditLedgerEntryID(newID()) }

// NewCreditReservationID returns a fresh random reservation identifier.
func NewCreditReservationID() CreditReservationID { return CreditReservationID(newID()) }

// Directory, call-card and request identifiers. They follow the same 32-lowercase-hex
// convention as OrderID and are deliberately separate types so an order ID can never be
// passed where a directory/card/request ID is expected.
type PracticeID string
type DoctorID string
type CallCardID string
type CallRequestID string
type AppointmentID string

// NewPracticeID returns a fresh random practice identifier.
func NewPracticeID() PracticeID { return PracticeID(newID()) }

// NewDoctorID returns a fresh random doctor identifier.
func NewDoctorID() DoctorID { return DoctorID(newID()) }

// NewCallCardID returns a fresh random call-card identifier.
func NewCallCardID() CallCardID { return CallCardID(newID()) }

// NewCallRequestID returns a fresh random call-request identifier.
func NewCallRequestID() CallRequestID { return CallRequestID(newID()) }

// NewAppointmentID returns a fresh random appointment identifier (seam only in 3A).
func NewAppointmentID() AppointmentID { return AppointmentID(newID()) }

// NewCallRequestCandidateID returns a fresh random candidate identifier.
func NewCallRequestCandidateID() string { return newID() }

// NewDirectoryImportRunID returns a fresh random import-run identifier.
func NewDirectoryImportRunID() string { return newID() }

// NewTranscriptSegmentID returns a fresh random transcript segment identifier.
func NewTranscriptSegmentID() string { return newID() }

// Withdrawal request, audit, refund-attempt and provider refund identifiers.
type WithdrawalRequestID string
type WithdrawalRequestEventID string
type WithdrawalRefundAttemptID string
type ProviderRefundRecordID string

// NewWithdrawalRequestID returns a fresh random withdrawal-request identifier.
func NewWithdrawalRequestID() WithdrawalRequestID { return WithdrawalRequestID(newID()) }

// NewWithdrawalRequestEventID returns a fresh random withdrawal audit-event identifier.
func NewWithdrawalRequestEventID() WithdrawalRequestEventID {
	return WithdrawalRequestEventID(newID())
}

// NewWithdrawalRefundAttemptID returns a fresh random refund-attempt identifier.
func NewWithdrawalRefundAttemptID() WithdrawalRefundAttemptID {
	return WithdrawalRefundAttemptID(newID())
}

// NewProviderRefundRecordID returns a fresh random provider-refund record identifier.
func NewProviderRefundRecordID() ProviderRefundRecordID { return ProviderRefundRecordID(newID()) }

// NewWithdrawalReceiptReference returns a customer-visible, non-secret receipt reference.
func NewWithdrawalReceiptReference() string { return "WR-" + newID()[:20] }
