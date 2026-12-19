package domain

import "time"

// UserID identifies a registered account.
type UserID string

// NewUserID returns a fresh random user identifier (32 lowercase hex chars).
func NewUserID() UserID { return UserID(newID()) }

// DeletionTombstoneEmail returns a unique non-deliverable address that releases the
// original email for a future account without retaining it in the user row.
func DeletionTombstoneEmail(id UserID) string {
	return "deleted+" + string(id) + "@deleted.invalid"
}

// AuthSource records how an account was created. It is internal and never serialized.
type AuthSource string

const (
	AuthSourceLegacyPassword AuthSource = "legacy_password"
	AuthSourceFirebase       AuthSource = "firebase"
)

// UserStatus is the account lifecycle state. It is internal and never serialized.
type UserStatus string

const (
	UserActive            UserStatus = "active"
	UserDeletionRequested UserStatus = "deletion_requested"
)

// User is a registered account. PasswordHash, FirebaseUID, AuthSource and Status are
// internal and never serialized. PhoneNumber and Email are server-derived from a
// verified identity token, never from client-supplied request fields.
type User struct {
	ID              UserID     `json:"id"`
	Email           string     `json:"email"` // normalized lowercase; tombstoned on deletion
	EmailVerified   bool       `json:"email_verified"`
	PhoneNumber     string     `json:"phone_number,omitempty"`
	PhoneVerified   bool       `json:"phone_verified"`
	PhoneVerifiedAt *time.Time `json:"-"`
	// PhoneTestVerified is the read-only marker for the isolated test-only phone fallback.
	// It is never written by the provider path and never authorizes a real call.
	PhoneTestVerified   bool       `json:"phone_test_verified"`
	PhoneTestVerifiedAt *time.Time `json:"-"`
	FirebaseUID         string     `json:"-"`
	PasswordHash        string     `json:"-"`
	AuthSource          AuthSource `json:"-"`
	Status              UserStatus `json:"-"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"-"`
}

// FirebaseUserInput is the verified identity claim set stored by the identity store.
type FirebaseUserInput struct {
	FirebaseUID     string
	Email           string
	EmailVerified   bool
	PhoneNumber     string
	PhoneVerified   bool
	PhoneVerifiedAt *time.Time
}

// VerifiedIdentity is the result of verifying a Firebase ID token. It is never stored.
type VerifiedIdentity struct {
	UID            string
	Email          string
	EmailVerified  bool
	PhoneNumber    string
	SignInProvider string
	AuthTime       time.Time
	IssuedAt       time.Time
	ExpiresAt      time.Time
}

// LegalDocumentVersion is one server-owned reviewed legal document.
type LegalDocumentVersion struct {
	ID            string `json:"document_id"`
	Version       string `json:"version"`
	EffectiveDate string `json:"effective_date"`
	Title         string `json:"title"`
	Path          string `json:"path"`
}

// LegalAcceptance records acceptance of an exact legal version.
type LegalAcceptance struct {
	DocumentID    string    `json:"document_id"`
	Version       string    `json:"version"`
	EffectiveDate string    `json:"effective_date"`
	Locale        string    `json:"locale"`
	AcceptedAt    time.Time `json:"accepted_at"`
}

// AccountDeletionRequest is the durable Phase 4 reconciliation anchor. The Stage 5B
// fields extend it with the data-deletion job state without changing Stage 2 behavior.
type AccountDeletionRequest struct {
	UserID            UserID     `json:"-"`
	RequestedAt       time.Time  `json:"-"`
	IdentityDeletedAt *time.Time `json:"-"`
	DataState         string     `json:"-"`
	DataAttempts      int        `json:"-"`
	LastErrorClass    string     `json:"-"`
	PolicyVersion     string     `json:"-"`
	DataCompletedAt   *time.Time `json:"-"`
}

// Session is one active login. TokenHash is sha256(hex) of the raw cookie token; the raw
// token is never stored, so a store leak yields no usable sessions.
type Session struct {
	TokenHash string    `json:"-"`
	UserID    UserID    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}
