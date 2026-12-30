package domain

import (
	"crypto/rand"
	"fmt"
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

// Promo audit codes are fixed and content-free. The generated code, points, limit and
// deadline are never stored in audit metadata.
const (
	PromoSubjectType       = "promo_code"
	PromoActionCodeCreate  = "promo.code.create"
	PromoReasonCodeCreated = "promo_code_created"
)

// PromoCodeLength and promoCodeAlphabet define the Crockford Base32 generator. The
// ambiguous I/L/O/U letters are excluded.
const PromoCodeLength = 12

const promoCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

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
