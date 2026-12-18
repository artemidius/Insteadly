package fake

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func sample() domain.VerifiedIdentity {
	return domain.VerifiedIdentity{
		UID: "uid-1", Email: "user@example.test", EmailVerified: true,
		SignInProvider: "password", AuthTime: time.Now(), IssuedAt: time.Now(),
		ExpiresAt: time.Now().Add(time.Hour),
	}
}

func TestFakeVerifyAndFailureStates(t *testing.T) {
	provider := New()
	provider.AddToken("valid", sample())
	got, err := provider.VerifyIDToken(context.Background(), "valid")
	if err != nil || got.UID != "uid-1" {
		t.Fatalf("valid = %+v, %v", got, err)
	}
	if _, err := provider.VerifyIDToken(context.Background(), "unknown"); !errors.Is(err, ports.ErrIdentityTokenInvalid) {
		t.Fatalf("unknown err = %v", err)
	}
	provider.SetTokenError("revoked", ports.ErrIdentityTokenInvalid)
	if _, err := provider.VerifyIDToken(context.Background(), "revoked"); !errors.Is(err, ports.ErrIdentityTokenInvalid) {
		t.Fatalf("revoked err = %v", err)
	}
	provider.SetVerifyError(ports.ErrIdentityProviderUnavailable)
	if _, err := provider.VerifyIDToken(context.Background(), "valid"); !errors.Is(err, ports.ErrIdentityProviderUnavailable) {
		t.Fatalf("outage err = %v", err)
	}
}

func TestFakeDeleteFailureAndObservation(t *testing.T) {
	provider := New()
	provider.SetDeleteError(ports.ErrIdentityProviderUnavailable)
	if err := provider.DeleteUser(context.Background(), "uid-1"); !errors.Is(err, ports.ErrIdentityProviderUnavailable) {
		t.Fatalf("delete err = %v", err)
	}
	if len(provider.DeletedUIDs()) != 0 || len(provider.DeleteCalls()) != 1 {
		t.Fatalf("delete observation = deleted:%v calls:%v", provider.DeletedUIDs(), provider.DeleteCalls())
	}
	provider.SetDeleteError(nil)
	if err := provider.DeleteUser(context.Background(), "uid-1"); err != nil {
		t.Fatal(err)
	}
	if len(provider.DeletedUIDs()) != 1 || provider.DeletedUIDs()[0] != "uid-1" {
		t.Errorf("deleted = %v", provider.DeletedUIDs())
	}
}

func TestFakeTokenResolver(t *testing.T) {
	provider := New()
	provider.SetTokenResolver(func(token string) (domain.VerifiedIdentity, error) {
		if token != "dynamic" {
			return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
		}
		identity := sample()
		identity.UID = "uid-dynamic"
		return identity, nil
	})
	got, err := provider.VerifyIDToken(context.Background(), "dynamic")
	if err != nil || got.UID != "uid-dynamic" {
		t.Fatalf("dynamic = %+v, %v", got, err)
	}
	if _, err := provider.VerifyIDToken(context.Background(), "missing"); !errors.Is(err, ports.ErrIdentityTokenInvalid) {
		t.Fatalf("missing err = %v", err)
	}
}
