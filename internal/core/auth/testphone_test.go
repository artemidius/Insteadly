package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestVerifyTestPhoneIsInertUnlessEnabledOutsideProduction(t *testing.T) {
	service, _, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "uid-test-phone", Email: "test-phone@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.VerifyTestPhone(ctx, user.ID, "+99900000002"); !errors.Is(err, ErrTestPhoneFallbackDisabled) {
		t.Fatalf("default VerifyTestPhone err = %v", err)
	}
	service.ConfigureTestPhoneFallback(true, "production")
	if _, err := service.VerifyTestPhone(ctx, user.ID, "+99900000002"); !errors.Is(err, ErrTestPhoneFallbackDisabled) {
		t.Fatalf("production VerifyTestPhone err = %v", err)
	}
	service.ConfigureTestPhoneFallback(true, "development")
	if _, err := service.VerifyTestPhone(ctx, user.ID, "not-a-phone"); err == nil {
		t.Fatal("invalid phone was accepted")
	}
	updated, err := service.VerifyTestPhone(ctx, user.ID, "+99900000002")
	if err != nil {
		t.Fatal(err)
	}
	if !updated.PhoneTestVerified || updated.PhoneVerified || updated.PhoneVerifiedAt != nil ||
		updated.PhoneNumber != "+99900000002" {
		t.Fatalf("test phone wrote provider state: %+v", updated)
	}
}

func TestRequireVerifiedPhoneGateHonorsInertTestMarker(t *testing.T) {
	service, _, _, _ := newFirebaseServiceForTest(t)
	markerOnly := domain.User{PhoneNumber: "+99900000002", PhoneTestVerified: true}
	if err := service.RequireVerifiedPhone(markerOnly); !errors.Is(err, ports.ErrPhoneVerificationRequired) {
		t.Fatalf("default marker err = %v", err)
	}
	service.ConfigureTestPhoneFallback(true, "development")
	if err := service.RequireVerifiedPhone(markerOnly); err != nil {
		t.Fatalf("enabled marker err = %v", err)
	}
	service.ConfigureTestPhoneFallback(true, "production")
	if err := service.RequireVerifiedPhone(markerOnly); !errors.Is(err, ports.ErrPhoneVerificationRequired) {
		t.Fatalf("production marker err = %v", err)
	}
	service.ConfigureTestPhoneFallback(false, "development")
	if err := service.RequireVerifiedPhone(domain.User{PhoneVerified: true}); err != nil {
		t.Fatalf("real verified phone err = %v", err)
	}
}
