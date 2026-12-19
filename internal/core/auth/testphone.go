package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// ErrTestPhoneFallbackDisabled is returned by VerifyTestPhone when the isolated test-only
// phone fallback is not enabled for a non-production environment.
var ErrTestPhoneFallbackDisabled = errors.New("test phone fallback is disabled")

// ConfigureTestPhoneFallback wires the isolated test-only phone policy onto the service.
// The flag is refused in production by config validation; this is defense in depth.
func (s *FirebaseService) ConfigureTestPhoneFallback(enabled bool, environment string) {
	s.testPhoneFallback = enabled
	s.environment = strings.TrimSpace(environment)
}

func (s *FirebaseService) testPhoneFallbackAllowed() bool {
	return s.testPhoneFallback && s.environment != "production"
}

// VerifyTestPhone records the phone and the separate test-only marker. It never sets or
// replaces the provider-owned PhoneVerifiedAt state, and it is inert unless the fallback
// is enabled for a non-production environment.
func (s *FirebaseService) VerifyTestPhone(ctx context.Context, userID domain.UserID, phone string) (domain.User, error) {
	if !s.testPhoneFallbackAllowed() {
		return domain.User{}, ErrTestPhoneFallbackDisabled
	}
	phone = strings.TrimSpace(phone)
	if !phonePattern.MatchString(phone) {
		return domain.User{}, &ValidationError{Problems: []string{"phone must be E.164 like +15551234567"}}
	}
	return s.identity.SetTestPhoneVerified(ctx, userID, phone, s.now().UTC())
}
