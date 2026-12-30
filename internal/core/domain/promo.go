package domain

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"
)

// PromoCode is the immutable admin-created promotion. It stores the points granted by a
// future activation, the exclusive UTC activation deadline and the total activation limit.
// The generated code is a bearer value; it is not a credit lot, ledger entry or price.
type PromoCode struct {
	ID              string
	Code            string
	Points          int
	ActivateBefore  time.Time
	ActivationLimit int
	ActivationsUsed int
	CreatedBy       UserID
	CreatedAt       time.Time
}

// Promo audit and ledger codes are fixed and content-free. The generated code, points,
// limit and deadline are never stored in audit metadata.
const (
	PromoSubjectType           = "promo_code"
	PromoActionCodeCreate      = "promo.code.create"
	PromoReasonCodeCreated     = "promo_code_created"
	PromoActionCodeActivate    = "promo.code.activate"
	PromoReasonCodeActivated   = "promo_code_activated"
	PromoActorKindOwner        = "owner"
	PromoGrantActor            = "promo"
	PromoGrantReason           = "promo_code_activated"
	PromoCreditsValidityMonths = 12
	MaxPromoCodeInputLength    = 64
)

// PromoCodeActivation is the immutable per-user activation row linking one code to the
// single credit lot it granted.
type PromoCodeActivation struct {
	PromoCodeID string
	UserID      UserID
	ActivatedAt time.Time
	CreditLotID CreditLotID
}

// PromoActivationLedgerKey is the deterministic ledger fence for a promo grant. It uses
// only internal ids, never the bearer code.
func PromoActivationLedgerKey(promoCodeID string, userID UserID) string {
	return "promo_activation:" + promoCodeID + ":" + string(userID)
}

// PromoCodeLength and promoCodeAlphabet define the Crockford Base32 generator. The
// ambiguous I/L/O/U letters are excluded.
const PromoCodeLength = 12

const promoCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NormalizePromoCode trims the submitted value, removes ASCII whitespace and hyphens,
// upper-cases ASCII letters and accepts only the canonical Crockford alphabet/length.
// It never substitutes ambiguous characters or echoes the submitted value.
func NormalizePromoCode(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || len(trimmed) > MaxPromoCodeInputLength {
		return "", false
	}
	var out strings.Builder
	out.Grow(PromoCodeLength)
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		switch c {
		case ' ', '\t', '\n', '\r', '\v', '\f', '-':
			continue
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if !strings.ContainsRune(promoCodeAlphabet, rune(c)) {
			return "", false
		}
		out.WriteByte(c)
	}
	if out.Len() != PromoCodeLength {
		return "", false
	}
	return out.String(), true
}

// NewPromoCreditLot constructs the single global-market promo lot for an activation. It
// has no purchase/offer fields and carries fixed non-empty grant actor/reason text.
func NewPromoCreditLot(userID UserID, promo PromoCode, now, expiresAt time.Time) (CreditLot, error) {
	if promo.ID == "" || promo.Points <= 0 {
		return CreditLot{}, fmt.Errorf("promo lot requires a valid promo code")
	}
	lot := CreditLot{
		ID:             NewCreditLotID(),
		UserID:         userID,
		Source:         CreditLotPromo,
		MarketID:       PromoGlobalMarketID,
		MarketTimezone: PromoGlobalMarketTimezone,
		CreditsGranted: promo.Points,
		ExpiresAt:      expiresAt.UTC(),
		GrantedBy:      PromoGrantActor,
		GrantReason:    PromoGrantReason,
		CreatedAt:      now.UTC(),
	}
	if err := ValidatePromoCreditLot(lot, now); err != nil {
		return CreditLot{}, err
	}
	return lot, nil
}

// ValidatePromoCreditLot verifies the promo-only lot shape: no purchase or offer, the
// global sentinel, a positive grant, fixed actor/reason and an exclusive future expiry.
func ValidatePromoCreditLot(lot CreditLot, now time.Time) error {
	if lot.ID == "" || lot.UserID == "" || lot.Source != CreditLotPromo {
		return fmt.Errorf("promo lot has an invalid identity or source")
	}
	if lot.PurchaseID != nil || lot.OfferID != "" || lot.OfferVersion != "" {
		return fmt.Errorf("promo lot must not carry purchase or offer fields")
	}
	if lot.MarketID != PromoGlobalMarketID || lot.MarketTimezone != PromoGlobalMarketTimezone {
		return fmt.Errorf("promo lot must use the global market sentinel")
	}
	if lot.CreditsGranted <= 0 || lot.GrantedBy != PromoGrantActor || lot.GrantReason != PromoGrantReason {
		return fmt.Errorf("promo lot has invalid grant fields")
	}
	if lot.ExpiresAt.IsZero() || !lot.ExpiresAt.After(now) {
		return fmt.Errorf("promo lot expiry must be in the future")
	}
	if lot.CreatedAt.IsZero() {
		return fmt.Errorf("promo lot requires a creation time")
	}
	return nil
}

// NewPromoCode returns 12 uniformly random Crockford Base32 characters.
func NewPromoCode() (string, error) {
	b := make([]byte, PromoCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = promoCodeAlphabet[int(b[i])%len(promoCodeAlphabet)]
	}
	return string(b), nil
}

// NewPromoCodeID returns a fresh opaque promo-code identifier.
func NewPromoCodeID() string { return newID() }

// ParsePromoActivateBefore converts a strict date-only admin value into the exclusive
// start of that UTC day. It never consults time.Local or a browser/database timezone.
func ParsePromoActivateBefore(value string) (time.Time, error) {
	if len(value) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("activate_before must be a YYYY-MM-DD UTC date")
	}
	parsed, err := time.ParseInLocation("2006-01-02", value, time.UTC)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, fmt.Errorf("activate_before must be a YYYY-MM-DD UTC date")
	}
	return parsed, nil
}

// FormatPromoActivateBefore returns the date-only UTC value derived from the stored
// instant. The browser must render this string without local-time conversion.
func FormatPromoActivateBefore(at time.Time) string {
	return at.UTC().Format("2006-01-02")
}

// PromoActivationOpen is the shared activation boundary: a code is open only strictly
// before its deadline. The Stage 3 transaction re-checks it with its own clock.
func PromoActivationOpen(deadline, now time.Time) bool {
	return now.UTC().Before(deadline.UTC())
}
