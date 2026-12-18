package firebase

import (
	"errors"
	"testing"
	"time"

	"firebase.google.com/go/v4/auth"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestMapTokenExtractsOnlyTrustedClaimFields(t *testing.T) {
	token := &auth.Token{
		UID:      "firebase-uid",
		AuthTime: 1_800_000_000,
		IssuedAt: 1_800_000_100,
		Expires:  1_800_000_200,
		Firebase: auth.FirebaseInfo{SignInProvider: "google.com"},
		Claims: map[string]interface{}{
			"email":          "User@Example.TEST",
			"email_verified": true,
			"phone_number":   "+99900000000",
			"some_other":     "not carried",
			"id_token":       "must not leak",
		},
	}
	got, err := mapToken(token)
	if err != nil {
		t.Fatalf("mapToken: %v", err)
	}
	if got.UID != "firebase-uid" || got.Email != "User@Example.TEST" || !got.EmailVerified ||
		got.PhoneNumber != "+99900000000" || got.SignInProvider != "google.com" ||
		got.AuthTime.Unix() != 1_800_000_000 || got.IssuedAt.Unix() != 1_800_000_100 ||
		got.ExpiresAt.Unix() != 1_800_000_200 {
		t.Errorf("mapped = %+v", got)
	}
	if got.AuthTime.Location() != time.UTC {
		t.Errorf("times must be UTC: %v", got.AuthTime)
	}
}

func TestMapTokenIncompleteAndInvalidPhone(t *testing.T) {
	cases := []struct {
		name  string
		token *auth.Token
	}{
		{"nil", nil},
		{"missing uid", &auth.Token{Claims: map[string]interface{}{"email": "a@example.test", "email_verified": true}}},
		{"missing email", &auth.Token{UID: "uid", Claims: map[string]interface{}{"email_verified": true}}},
		{"wrong email_verified", &auth.Token{UID: "uid", Claims: map[string]interface{}{"email": "a@example.test", "email_verified": "yes"}}},
		{"bad phone", &auth.Token{UID: "uid", Claims: map[string]interface{}{"email": "a@example.test", "email_verified": true, "phone_number": "12345"}}},
		{"missing exp", &auth.Token{UID: "uid", Claims: map[string]interface{}{"email": "a@example.test", "email_verified": true}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := mapToken(tc.token)
			want := ports.ErrIdentityIncomplete
			if tc.name == "missing exp" {
				want = ports.ErrIdentityTokenInvalid
			}
			if !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
		})
	}
}
