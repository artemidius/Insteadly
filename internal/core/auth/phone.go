package auth

import "github.com/artemidius/insteadly/internal/core/domain"

// PhoneVerifiedForCall is the single shared call-phone predicate. A provider-verified
// phone always qualifies; there is no product test marker.
func PhoneVerifiedForCall(user domain.User) bool {
	return user.PhoneVerified
}
