// Package ports defines the contracts the core consumes. Every implementation lives
// under internal/adapters; the core never imports an adapter (DESIGN.md §1.2, §2.2).
//
// The doc comments are the executable contract: they specify error semantics, channel
// closure rules, and backpressure behavior that every adapter must honor.
package ports

import "errors"

// Sentinel errors the core expects from adapters.
var (
	// ErrNotFound is returned when a requested record or blob does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict is returned when a create would overwrite an existing record.
	ErrConflict = errors.New("conflict")
	// ErrNotImplemented marks a provider that is configured but not wired yet.
	ErrNotImplemented = errors.New("not implemented")
)

// Identity, legal and account sentinels. Adapters wrap these so core code can map
// provider and storage failures onto stable HTTP codes without exposing details.
var (
	ErrIdentityTokenInvalid        = errors.New("identity token invalid")
	ErrIdentityTokenReused         = errors.New("identity token reused")
	ErrIdentityProviderUnavailable = errors.New("identity provider unavailable")
	ErrIdentityIncomplete          = errors.New("identity incomplete")
	ErrLegalUnavailable            = errors.New("legal documents unavailable")
	ErrConsentRequired             = errors.New("consent required")
	ErrAccountConflict             = errors.New("account conflict")
	ErrIdentityMismatch            = errors.New("identity mismatch")
	ErrReauthRequired              = errors.New("reauthentication required")
	ErrAccountDeletionPending      = errors.New("account deletion pending")
	ErrPhoneVerificationRequired   = errors.New("phone verification required")
	ErrAccountRestricted           = errors.New("account restricted")
	ErrAccountSuspended            = errors.New("account suspended")
)

// Admin account-management sentinels. The store evaluates the last-admin guard in the
// same transaction as the mutation and audit row.
var (
	ErrAdminForbidden = errors.New("admin access required")
	ErrSelfAction     = errors.New("self action refused")
	ErrLastAdmin      = errors.New("last eligible admin")
)

// Stage 3A directory, call-card, intake and assistant sentinels. Adapters wrap them so
// the HTTP layer can map stable codes without exposing provider/storage details.
var (
	ErrDirectoryUnavailable     = errors.New("directory unavailable")
	ErrCardChanged              = errors.New("card changed")
	ErrCardConfirmed            = errors.New("card confirmed")
	ErrAssistantUnavailable     = errors.New("assistant unavailable")
	ErrAssistantInvalidResponse = errors.New("assistant invalid response")
	ErrRateLimited              = errors.New("rate limited")
	ErrInvalidInput             = errors.New("invalid input")
)

// Stage 3B credit/payment sentinels.
var (
	ErrPaymentsUnavailable       = errors.New("payments unavailable")
	ErrNotPurchasable            = errors.New("not purchasable")
	ErrCreditsUnavailable        = errors.New("credits unavailable")
	ErrInsufficientCredits       = errors.New("insufficient credits")
	ErrReservationState          = errors.New("reservation state conflict")
	ErrLotNotActive              = errors.New("credit lot is not active")
	ErrWithdrawalBlocked         = errors.New("withdrawal blocked by an open reservation or purchase state")
	ErrWithdrawalState           = errors.New("withdrawal state conflict")
	ErrWithdrawalsClosed         = errors.New("withdrawals are not approved")
	ErrWithdrawalConfirm         = errors.New("withdrawal refund requires explicit confirmation")
	ErrPromoCodeInvalid          = errors.New("promo code is not valid")
	ErrPromoCodeExpired          = errors.New("promo code has expired")
	ErrPromoCodeExhausted        = errors.New("promo code activation limit reached")
	ErrPromoCodeAlreadyActivated = errors.New("promo code already activated by this user")
	// ErrRefundNotSubmitted marks a definitive refund-create failure that happened before
	// any provider refund-create request was sent (local validation, PaymentIntent read or a
	// provider 4xx rejection). The durable attempt may be marked failed so the operator can
	// retry or abandon. Network/timeout and post-create failures are ambiguous and keep the
	// attempt in progress.
	ErrRefundNotSubmitted = errors.New("refund request was not submitted to the provider")
)
