package domain

import "time"

// Support roles and scopes are fixed and additive.
const (
	SupportRoleSupportAgent = "support_agent"
	SupportRolePrivacyAdmin = "privacy_admin"

	SupportStatusActive  = "active"
	SupportStatusRevoked = "revoked"

	SupportSubjectCallRequest    = "call_request"
	SupportSubjectPurchase       = "purchase"
	SupportSubjectCreditLot      = "credit_lot"
	SupportSubjectSupportRequest = "support_request"

	SupportScopeMetadata   = "metadata"
	SupportScopeTranscript = "transcript"
	SupportScopeCredits    = "credits"
	SupportScopeMessage    = "message"
)

// SupportOperator is the DB staff allowlist entry. Production provisioning remains an
// owner gate; the repo provides no staff account or credential.
type SupportOperator struct {
	UserID    UserID     `json:"user_id"`
	Role      string     `json:"role"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	CreatedBy string     `json:"created_by"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	RevokedBy string     `json:"revoked_by,omitempty"`
}

// SupportGrant is a just-in-time, scoped, expiring grant for a different staff actor.
type SupportGrant struct {
	ID              string     `json:"id"`
	OperatorUserID  UserID     `json:"operator_user_id"`
	SubjectType     string     `json:"subject_type"`
	SubjectID       string     `json:"subject_id"`
	Scope           string     `json:"scope"`
	TicketRef       string     `json:"ticket_ref"`
	Reason          string     `json:"reason"`
	CreatedByUserID UserID     `json:"created_by_user_id"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	RevokedBy       string     `json:"revoked_by,omitempty"`
}

// OperatorAuditEvent is append-only and content-free. It has no FK to subjects/users so
// it survives account deletion; metadata holds safe scalar/count keys only.
type OperatorAuditEvent struct {
	ID          string         `json:"id"`
	OccurredAt  time.Time      `json:"occurred_at"`
	ActorKind   string         `json:"actor_kind"`
	ActorUserID UserID         `json:"actor_user_id"`
	ActorRole   string         `json:"actor_role"`
	Action      string         `json:"action"`
	SubjectType string         `json:"subject_type,omitempty"`
	SubjectID   string         `json:"subject_id,omitempty"`
	GrantID     string         `json:"grant_id,omitempty"`
	RequestID   string         `json:"request_id,omitempty"`
	Outcome     string         `json:"outcome"`
	ReasonCode  string         `json:"reason_code"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// NewSupportGrantID returns a fresh opaque grant identifier.
func NewSupportGrantID() string { return newID() }

// NewOperatorAuditID returns a fresh opaque audit identifier.
func NewOperatorAuditID() string { return newID() }
