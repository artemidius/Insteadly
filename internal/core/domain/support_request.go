package domain

import "time"

// Support request categories, sources, statuses and safe reason codes are fixed. They are
// codes, not legal copy; the owner/counsel supplies any customer-facing notice copy.
const (
	SupportCategoryAccount   = "account"
	SupportCategoryCall      = "call"
	SupportCategoryCredits   = "credits"
	SupportCategoryTechnical = "technical"
	SupportCategoryPrivacy   = "privacy"
	SupportCategoryOther     = "other"

	SupportRequestSourceAccount = "account"
	SupportRequestSourceEmail   = "email"
	SupportRequestSourcePost    = "post"

	SupportRequestStatusReceived    = "received"
	SupportRequestStatusUnderReview = "under_review"
	SupportRequestStatusResolved    = "resolved"
	SupportRequestStatusClosed      = "closed"

	SupportReasonSubmitted       = "owner_request"
	SupportReasonOperatorIntake  = "operator_intake"
	SupportReasonTriage          = "triage"
	SupportReasonHandled         = "handled"
	SupportReasonDuplicate       = "duplicate"
	SupportReasonWithdrawn       = "withdrawn"
	SupportReasonNoResponse      = "no_response"
	SupportReasonSpam            = "spam"
	SupportMessageMaxRunes       = 2000
	SupportIdempotencyKeyMaxSize = 200
)

// SupportRequest is an owner-scoped support intake with a durable in-account receipt.
// Message is the optional bounded customer message; SourceEvidence is operator-only
// email/post evidence and is never included in the staff queue projection.
type SupportRequest struct {
	ID               string
	UserID           UserID
	ReceiptReference string
	Category         string
	Message          string
	Source           string
	SourceEvidence   string
	Status           string
	IdempotencyKey   string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ClosedAt         *time.Time
	LastActor        string
	LastReasonCode   string
}

// SupportRequestMetadata is the content-free staff queue projection. It never carries the
// message or operator evidence.
type SupportRequestMetadata struct {
	ID               string
	UserID           UserID
	ReceiptReference string
	Category         string
	Status           string
	Source           string
	HasMessage       bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ClosedAt         *time.Time
	LastReasonCode   string
}

// SupportRequestEvent is the append-only support request history. It stores safe codes
// and actor identifiers, never message content.
type SupportRequestEvent struct {
	ID         string
	RequestID  string
	UserID     UserID
	Actor      string
	ActorKind  string
	Action     string
	ReasonCode string
	CreatedAt  time.Time
}

// NewSupportRequestID returns a fresh opaque support request identifier.
func NewSupportRequestID() string { return newID() }

// NewSupportRequestEventID returns a fresh opaque support request event identifier.
func NewSupportRequestEventID() string { return newID() }

// NewSupportRequestReceiptReference returns a customer-visible, non-secret receipt.
func NewSupportRequestReceiptReference() string { return "SR-" + newID()[:20] }
