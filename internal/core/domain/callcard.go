package domain

import "time"

// CallCardStatus is the card lifecycle in 3A: a draft can be edited; a confirmed card is
// immutable and has exactly one request.
type CallCardStatus string

const (
	CallCardDraft     CallCardStatus = "draft"
	CallCardConfirmed CallCardStatus = "confirmed"
)

// TargetMode selects one visible practice or lets the future scheduler choose a suitable
// practice under a stored policy.
type TargetMode string

const (
	TargetSpecificPractice TargetMode = "specific_practice"
	TargetAnySuitable      TargetMode = "any_suitable"
)

// Relationship values allowed for the requester.
const (
	RelationshipSelf            = "self"
	RelationshipParentGuardian  = "parent_guardian"
	RelationshipCaregiver       = "caregiver"
	RelationshipOtherAuthorized = "other_authorized"
)

// AuthorizationConsentDocumentID labels the server-written authorization attestation row
// in the call-request consent snapshot. It is not client-supplied legal text.
const AuthorizationConsentDocumentID = "authorization_to_book"

// CallCardTarget is the explicit call target. MaxCreditSpend is 1 for a specific
// practice and 1..server cap for an any-suitable policy.
type CallCardTarget struct {
	Mode           TargetMode  `json:"mode"`
	PracticeID     *PracticeID `json:"practice_id,omitempty"`
	SpecialtyCode  *string     `json:"specialty_code,omitempty"`
	MaxCreditSpend int         `json:"max_credit_spend"`
}

// Requester is the person asking for the call.
type Requester struct {
	FullName     string `json:"full_name"`
	Relationship string `json:"relationship"`
}

// CallCardPatient is the patient named in the call request. DateOfBirth is optional
// YYYY-MM-DD. The name avoids colliding with the legacy order Patient type.
type CallCardPatient struct {
	FullName    string  `json:"full_name"`
	DateOfBirth *string `json:"date_of_birth,omitempty"`
}

// TimeWindow is a same-day market-local preferred call window.
type TimeWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// CallCardPreferences are the call preferences. PreferredDays are mon..sun.
type CallCardPreferences struct {
	PreferredDays        []string     `json:"preferred_days,omitempty"`
	PreferredTimeWindows []TimeWindow `json:"preferred_time_windows,omitempty"`
	CallLanguage         string       `json:"call_language"`
	ExcludedPracticeIDs  []PracticeID `json:"excluded_practice_ids,omitempty"`
	Exclusions           string       `json:"exclusions,omitempty"`
	Notes                string       `json:"notes,omitempty"`
}

// CallCard is the server-owned call-card record. UserID is never serialized; owner
// scoping comes from the session and store queries.
type CallCard struct {
	ID                    CallCardID          `json:"id"`
	UserID                UserID              `json:"-"`
	MarketID              string              `json:"market_id"`
	Locale                string              `json:"locale"`
	Status                CallCardStatus      `json:"status"`
	Revision              int                 `json:"revision"`
	Target                CallCardTarget      `json:"target"`
	Requester             Requester           `json:"requester"`
	Patient               CallCardPatient     `json:"patient"`
	Reason                string              `json:"reason"`
	Preferences           CallCardPreferences `json:"preferences"`
	AuthorizationAttested bool                `json:"authorization_attested"`
	ConsentSnapshot       []LegalAcceptance   `json:"consent_snapshot,omitempty"`
	ConfirmedAt           *time.Time          `json:"confirmed_at,omitempty"`
	CreatedAt             time.Time           `json:"created_at"`
	UpdatedAt             time.Time           `json:"updated_at"`
}

// CallRequest is a confirmed, unscheduled call request. Phase 3 owns scheduling states.
// The target policy is persisted here; candidates are snapshots frozen at confirmation.
type CallRequest struct {
	ID                  CallRequestID          `json:"id"`
	UserID              UserID                 `json:"-"`
	CardID              CallCardID             `json:"card_id"`
	MarketID            string                 `json:"market_id"`
	Locale              string                 `json:"locale"`
	Target              CallCardTarget         `json:"target"`
	CallLanguage        string                 `json:"call_language"`
	ExcludedPracticeIDs []PracticeID           `json:"excluded_practice_ids,omitempty"`
	Status              string                 `json:"status"`
	Outcome             *Outcome               `json:"outcome,omitempty"`
	NextAttemptAt       *time.Time             `json:"next_attempt_at,omitempty"`
	Attempts            int                    `json:"attempt_count"`
	BlockedReason       string                 `json:"blocked_reason,omitempty"`
	ConfirmedAt         time.Time              `json:"confirmed_at"`
	CompletedAt         *time.Time             `json:"completed_at,omitempty"`
	CancelRequestedAt   *time.Time             `json:"cancel_requested_at,omitempty"`
	CancelledAt         *time.Time             `json:"cancelled_at,omitempty"`
	CancelledBy         string                 `json:"cancelled_by,omitempty"`
	CreatedAt           time.Time              `json:"created_at"`
	UpdatedAt           time.Time              `json:"updated_at"`
	Candidates          []CallRequestCandidate `json:"candidates,omitempty"`
	Consents            []LegalAcceptance      `json:"consents,omitempty"`
	LeaseOwner          string                 `json:"lease_owner,omitempty"`
	LeaseUntil          *time.Time             `json:"lease_until,omitempty"`
}

// CallRequestCandidate is an immutable practice snapshot selected at confirmation. Only
// specific_practice cards get one in 3A; any_suitable resolves later in Phase 3.
type CallRequestCandidate struct {
	ID               string        `json:"id"`
	RequestID        CallRequestID `json:"request_id"`
	PracticeID       PracticeID    `json:"practice_id"`
	PracticeSnapshot Practice      `json:"practice_snapshot"`
	Status           string        `json:"status"`
	Position         int           `json:"position"`
	AttemptCount     int           `json:"attempt_count"`
	CreatedAt        time.Time     `json:"created_at"`
}

// Appointment is a domain/table seam only in 3A. No 3A/3B endpoint or service creates
// one; Phase 3 owns creation from tool-confirmed call outcomes.
type Appointment struct {
	ID                    AppointmentID `json:"id"`
	UserID                UserID        `json:"user_id,omitempty"`
	RequestID             CallRequestID `json:"request_id"`
	CandidateID           *string       `json:"candidate_id,omitempty"`
	PracticeID            PracticeID    `json:"practice_id"`
	DoctorID              *DoctorID     `json:"doctor_id,omitempty"`
	DoctorName            string        `json:"doctor_name,omitempty"`
	PracticeName          string        `json:"practice_name,omitempty"`
	StartsAt              time.Time     `json:"starts_at"`
	EndsAt                time.Time     `json:"ends_at"`
	Timezone              string        `json:"timezone"`
	ConfirmationReference string        `json:"confirmation_reference,omitempty"`
	SourceCallID          *CallID       `json:"source_call_id,omitempty"`
	Status                string        `json:"status"`
	CreatedAt             time.Time     `json:"created_at"`
	UpdatedAt             time.Time     `json:"updated_at"`
}

// IntakeDraftInput is the bounded input for the assistant draft port. Message is the
// latest user message; Draft is the server-validated current form values.
type IntakeDraftInput struct {
	Locale             string   `json:"locale"`
	MarketID           string   `json:"market_id"`
	Message            string   `json:"message"`
	Draft              CallCard `json:"draft"`
	AllowedSpecialties []string `json:"allowed_specialties,omitempty"`
}

// IntakeDraftProposal is provided by an assistant. It is a proposal only: the server
// validates and returns it, never persists or submits it.
type IntakeDraftProposal struct {
	Draft             CallCard         `json:"draft"`
	FollowUpQuestions []string         `json:"follow_up_questions,omitempty"`
	Safety            SafetyAssessment `json:"safety"`
}

// SafetyAssessment is the assistant/service safety result. A blocked response never
// carries usable field suggestions.
type SafetyAssessment struct {
	Emergency              bool   `json:"emergency"`
	MedicalAdviceRequested bool   `json:"medical_advice_requested"`
	Blocked                bool   `json:"blocked"`
	ReasonCode             string `json:"reason_code,omitempty"`
}
