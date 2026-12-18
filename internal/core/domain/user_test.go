package domain

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestNewUserIDFormat(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{32}$`)
	seen := make(map[UserID]struct{}, 64)
	for i := 0; i < 64; i++ {
		id := NewUserID()
		if !pattern.MatchString(string(id)) {
			t.Fatalf("id %q is not 32 lowercase hex", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate user id %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestUserJSONOmitsPasswordHash(t *testing.T) {
	u := User{
		ID:           NewUserID(),
		Email:        "user@example.test",
		PasswordHash: "$2a$12$secret-bcrypt-hash",
		CreatedAt:    time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC),
	}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "secret-bcrypt-hash") ||
		strings.Contains(string(data), "password_hash") ||
		strings.Contains(string(data), "PasswordHash") {
		t.Fatalf("user JSON leaks the password hash: %s", data)
	}
	for _, want := range []string{string(u.ID), u.Email, "created_at"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("user JSON is missing %q: %s", want, data)
		}
	}
}

func TestSessionJSONOmitsTokenHash(t *testing.T) {
	s := Session{
		TokenHash: "sha256-hex-secret",
		UserID:    NewUserID(),
		ExpiresAt: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC),
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "sha256-hex-secret") || strings.Contains(string(data), "token_hash") {
		t.Fatalf("session JSON leaks the token hash: %s", data)
	}
	if !strings.Contains(string(data), string(s.UserID)) || !strings.Contains(string(data), "expires_at") {
		t.Errorf("session JSON is missing expected fields: %s", data)
	}
}

func TestUserJSONHidesIdentityInternalsAndShowsVerifiedFields(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	u := User{
		ID:              NewUserID(),
		Email:           "user@example.test",
		EmailVerified:   true,
		PhoneNumber:     "+99900000000",
		PhoneVerified:   true,
		PhoneVerifiedAt: &at,
		FirebaseUID:     "firebase-secret-uid",
		PasswordHash:    "bcrypt-secret-hash",
		AuthSource:      AuthSourceFirebase,
		Status:          UserDeletionRequested,
		CreatedAt:       at,
		UpdatedAt:       at,
	}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw := string(data)
	for _, forbidden := range []string{
		"firebase-secret-uid", "bcrypt-secret-hash", "firebase_uid", "password_hash",
		"auth_source", `"status"`, "updated_at",
	} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("user JSON leaks %q: %s", forbidden, raw)
		}
	}
	for _, want := range []string{`"email_verified":true`, `"phone_number":"+99900000000"`, `"phone_verified":true`} {
		if !strings.Contains(raw, want) {
			t.Errorf("user JSON missing %q: %s", want, raw)
		}
	}

	withoutPhone := User{ID: NewUserID(), Email: "user@example.test"}
	data, err = json.Marshal(withoutPhone)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "phone_number") {
		t.Errorf("absent phone should be omitted: %s", data)
	}
}
