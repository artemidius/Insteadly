package domain

import "time"

// NotificationKind is the fixed Stage 5A event set. It never carries free text.
type NotificationKind string

const (
	NotificationCallOutcome              NotificationKind = "call_outcome"
	NotificationCreditExpiring           NotificationKind = "credit_expiring"
	NotificationCreditExpired            NotificationKind = "credit_expired"
	NotificationWithdrawalReceived       NotificationKind = "withdrawal_received"
	NotificationWithdrawalStatus         NotificationKind = "withdrawal_status"
	NotificationWithdrawalRefunded       NotificationKind = "withdrawal_refunded"
	NotificationWithdrawalRejected       NotificationKind = "withdrawal_rejected"
	NotificationWithdrawalClosedNoRefund NotificationKind = "withdrawal_closed_no_refund"
)

// NotificationOutcome is the safe call-outcome category. Detail/fail text, practice,
// doctor, appointment, card and transcript data are never part of a notification.
type NotificationOutcome string

const (
	NotifyOutcomeBooked         NotificationOutcome = "booked"
	NotifyOutcomeCallbackNeeded NotificationOutcome = "callback_needed"
	NotifyOutcomeFailed         NotificationOutcome = "failed"
	NotifyOutcomeAborted        NotificationOutcome = "aborted"
)

// NotificationSubjectType identifies the internal subject an event refers to.
type NotificationSubjectType string

const (
	NotificationSubjectCallRequest       NotificationSubjectType = "call_request"
	NotificationSubjectCreditLot         NotificationSubjectType = "credit_lot"
	NotificationSubjectWithdrawalRequest NotificationSubjectType = "withdrawal_request"
)

// NotificationEvent is one durable, deduplicated fact-derived event. There is no
// free-text payload and no health/card/transcript content.
type NotificationEvent struct {
	ID              string                  `json:"id"`
	UserID          UserID                  `json:"user_id"`
	Kind            NotificationKind        `json:"kind"`
	SubjectType     NotificationSubjectType `json:"subject_type"`
	SubjectID       string                  `json:"subject_id"`
	Outcome         NotificationOutcome     `json:"outcome,omitempty"`
	CreditExpiresAt *time.Time              `json:"credit_expires_at,omitempty"`
	OccurredAt      time.Time               `json:"occurred_at"`
	CreatedAt       time.Time               `json:"created_at"`
	DedupeKey       string                  `json:"dedupe_key"`
}

// NotificationCategoryPreference is the owner choice for an optional category that is
// not one of the four legacy booleans. Absence means the approved policy default.
type NotificationCategoryPreference struct {
	Email bool `json:"email"`
	InApp bool `json:"in_app"`
}

// NotificationPreference stores the legacy category/channel choices plus explicit
// per-category choices. Absence of a row means the owner-reviewed policy defaults.
type NotificationPreference struct {
	UserID              UserID                                    `json:"user_id"`
	Locale              string                                    `json:"locale"`
	CallOutcomesEmail   bool                                      `json:"call_outcomes_email"`
	CallOutcomesInApp   bool                                      `json:"call_outcomes_in_app"`
	CreditExpiryEmail   bool                                      `json:"credit_expiry_email"`
	CreditExpiryInApp   bool                                      `json:"credit_expiry_in_app"`
	CategoryPreferences map[string]NotificationCategoryPreference `json:"category_preferences,omitempty"`
	UpdatedAt           time.Time                                 `json:"updated_at"`
}

// InAppNotification is the owner read projection.
type InAppNotification struct {
	ID              string                  `json:"id"`
	EventID         string                  `json:"event_id"`
	UserID          UserID                  `json:"user_id"`
	Kind            NotificationKind        `json:"kind"`
	Outcome         NotificationOutcome     `json:"outcome,omitempty"`
	SubjectType     NotificationSubjectType `json:"subject_type"`
	SubjectID       string                  `json:"subject_id"`
	CreditExpiresAt *time.Time              `json:"credit_expires_at,omitempty"`
	CreatedAt       time.Time               `json:"created_at"`
	ReadAt          *time.Time              `json:"read_at,omitempty"`
}

// EmailOutboxState is the durable delivery state machine.
type EmailOutboxState string

const (
	EmailPending    EmailOutboxState = "pending"
	EmailSending    EmailOutboxState = "sending"
	EmailRetry      EmailOutboxState = "retry"
	EmailSent       EmailOutboxState = "sent"
	EmailFailed     EmailOutboxState = "failed"
	EmailSuppressed EmailOutboxState = "suppressed"
	EmailCancelled  EmailOutboxState = "cancelled"
)

// EmailOutboxItem stores no recipient address. RecipientHash is keyed (HMAC) and empty
// until send time; the address is resolved from the user record only when sending.
type EmailOutboxItem struct {
	ID                string           `json:"id"`
	EventID           string           `json:"event_id"`
	UserID            UserID           `json:"user_id"`
	Kind              NotificationKind `json:"kind"`
	State             EmailOutboxState `json:"state"`
	Attempts          int              `json:"attempts"`
	NextAttemptAt     time.Time        `json:"next_attempt_at"`
	LeaseOwner        string           `json:"lease_owner,omitempty"`
	LeaseUntil        *time.Time       `json:"lease_until,omitempty"`
	LastErrorClass    string           `json:"last_error_class,omitempty"`
	ProviderMessageID string           `json:"provider_message_id,omitempty"`
	RecipientHash     string           `json:"recipient_hash,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
	SentAt            *time.Time       `json:"sent_at,omitempty"`
}

// PendingEmailFeedback stores a signed provider feedback event whose provider message
// id has not yet been linked to an outbox row. It carries no recipient, subject, body or
// provider payload and is cleared once applied.
type PendingEmailFeedback struct {
	ProviderMessageID string    `json:"provider_message_id"`
	Kind              string    `json:"kind"`
	CreatedAt         time.Time `json:"created_at"`
}

// EmailSuppression is a keyed recipient hash only, never a raw address.
type EmailSuppression struct {
	RecipientHash string    `json:"-"`
	Reason        string    `json:"reason"`
	Source        string    `json:"source"`
	CreatedAt     time.Time `json:"created_at"`
}

// NotificationFact read models contain only internal IDs, safe categories and times.
type CallOutcomeFact struct {
	RequestID   string
	UserID      UserID
	CompletedAt time.Time
	Outcome     NotificationOutcome
	AbortSource string
}

type CreditExpiryFact struct {
	LedgerEntryID string
	LotID         string
	UserID        UserID
	ExpiresAt     time.Time
	Credits       int
	OccurredAt    time.Time
}

type CreditReminderFact struct {
	LotID     string
	UserID    UserID
	ExpiresAt time.Time
	Available int
}

// WithdrawalNotificationFact is the safe confirmation trigger derived from committed
// withdrawal state. It carries no amount, card, reason or free text.
type WithdrawalNotificationFact struct {
	RequestID  string
	UserID     UserID
	OccurredAt time.Time
	Status     WithdrawalStatus
}

// NewNotificationEventID returns a fresh opaque event identifier.
func NewNotificationEventID() string { return newID() }

// NewInAppNotificationID returns a fresh opaque in-app identifier.
func NewInAppNotificationID() string { return newID() }

// NewEmailOutboxID returns a fresh opaque outbox identifier.
func NewEmailOutboxID() string { return newID() }
