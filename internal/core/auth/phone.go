package auth

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// PhoneVerifiedForCall is the single shared call-phone predicate. A provider-verified
// phone always qualifies. The isolated test-only marker qualifies only when the caller
// explicitly allows test markers (the demo composition with 6C's non-production flag).
// The real call path passes false and therefore never accepts the test marker.
func PhoneVerifiedForCall(user domain.User, allowTestMarker bool) bool {
	if user.PhoneVerified {
		return true
	}
	return allowTestMarker && user.PhoneTestVerified && strings.TrimSpace(user.PhoneNumber) != ""
}
