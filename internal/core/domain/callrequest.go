package domain

import (
	"errors"
	"time"
)

// Call request lifecycle states. A request is created confirmed by the call-card
// confirmation; only the calls scheduler moves it through scheduling/calling.
const (
	RequestConfirmed    = "confirmed"
	RequestNeedsCredits = "needs_credits"
	RequestScheduled    = "scheduled"
	RequestCalling      = "calling"
	RequestCompleted    = "completed"
	RequestCancelled    = "cancelled"
)

// Candidate lifecycle states.
const (
	CandidateSelected  = "selected"
	CandidateActive    = "active"
	CandidateExhausted = "exhausted"
	CandidateBooked    = "booked"
	CandidateCallback  = "callback"
	CandidateSkipped   = "skipped"
)

// CallAttemptStatus is the orchestrator and engine state of one attempt.
type CallAttemptStatus string

const (
	AttemptPreparing CallAttemptStatus = "preparing"
	AttemptScheduled CallAttemptStatus = "scheduled"
	AttemptDialing   CallAttemptStatus = "dialing"
	AttemptRinging   CallAttemptStatus = "ringing"
	AttemptInCall    CallAttemptStatus = "in_call"
	AttemptFinished  CallAttemptStatus = "finished"
	AttemptCancelled CallAttemptStatus = "cancelled"
)

// AbortSource is the trusted actor/source of an engine aborted outcome. It is set by
// the runner/agent, never by the model or a client.
type AbortSource string

const (
	AbortUnknown        AbortSource = ""
	AbortConsumer       AbortSource = "consumer"
	AbortFarEnd         AbortSource = "far_end"
	AbortAgent          AbortSource = "agent"
	AbortSystem         AbortSource = "system"
	AbortOperator       AbortSource = "operator"
	AbortRunnerShutdown AbortSource = "runner_shutdown"
	AbortKillSwitch     AbortSource = "kill_switch"
)

// Trusted context causes. context.WithCancelCause carries these to the runner, which
// maps them to the actor above without parsing any model or provider text.
var (
	ErrAbortConsumer       = errors.New("insteadly: consumer aborted call")
	ErrAbortOperator       = errors.New("insteadly: operator aborted call")
	ErrAbortRunnerShutdown = errors.New("insteadly: runner shutdown")
	ErrAbortKillSwitch     = errors.New("insteadly: kill switch")
)

// AbortSourceFromCause maps a trusted internal cause to its actor. An unrecognized
// cause is the safe system default (release), never a free consumer rule.
func AbortSourceFromCause(err error) AbortSource {
	switch {
	case errors.Is(err, ErrAbortConsumer):
		return AbortConsumer
	case errors.Is(err, ErrAbortOperator):
		return AbortOperator
	case errors.Is(err, ErrAbortRunnerShutdown):
		return AbortRunnerShutdown
	case errors.Is(err, ErrAbortKillSwitch):
		return AbortKillSwitch
	default:
		return AbortSystem
	}
}

// CallBrief is the optional engine context for a call-request attempt. It is nil for
// legacy orders and is never persisted as a second card copy.
type CallBrief struct {
	CallLanguage         string       `json:"-"`
	LanguagePack         string       `json:"-"`
	STTLanguage          string       `json:"-"`
	TTSVoice             string       `json:"-"`
	PracticeTimezone     string       `json:"-"`
	MarketTimezone       string       `json:"-"`
	PreferredDays        []string     `json:"-"`
	PreferredTimeWindows []TimeWindow `json:"-"`
	Exclusions           string       `json:"-"`
	Notes                string       `json:"-"`
	Requester            Requester    `json:"-"`
}

// CallAttempt is one durable call attempt. Internal health/credit/finalization fields
// are never serialized to the owner.
type CallAttempt struct {
	ID            CallID            `json:"id"`
	RequestID     CallRequestID     `json:"request_id"`
	UserID        UserID            `json:"user_id"`
	CandidateID   string            `json:"candidate_id"`
	PracticeID    PracticeID        `json:"practice_id"`
	AttemptNumber int               `json:"attempt_number"`
	Status        CallAttemptStatus `json:"status"`
	Outcome       *Outcome          `json:"outcome"`
	DialPractice  Practice          `json:"dial_practice"`
	// Selected certified language profile and market timezone, persisted when the attempt
	// is scheduled. The engine projection uses these instead of hardcoded values.
	LanguagePack         string               `json:"language_pack,omitempty"`
	STTLanguage          string               `json:"stt_language,omitempty"`
	TTSVoice             string               `json:"tts_voice,omitempty"`
	MarketTimezone       string               `json:"market_timezone,omitempty"`
	ConnectedAt          *time.Time           `json:"connected_at,omitempty"`
	RunnerError          bool                 `json:"runner_error,omitempty"`
	TranscriptIncomplete bool                 `json:"transcript_incomplete,omitempty"`
	CreditReservationID  *CreditReservationID `json:"credit_reservation_id,omitempty"`
	FinalizationState    string               `json:"finalization_state"`
	FinalizationPlan     *AttemptFinalization `json:"finalization_plan,omitempty"`
	ScheduledFor         time.Time            `json:"scheduled_for"`
	StartedAt            *time.Time           `json:"started_at,omitempty"`
	FinishedAt           *time.Time           `json:"finished_at,omitempty"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	Captured             map[string]string    `json:"captured,omitempty"`
}

// AttemptFinalization is the request-store transaction input produced by the calls
// service after the idempotent credit step.
type AttemptFinalization struct {
	AttemptID       CallID
	RequestID       CallRequestID
	UserID          UserID
	CandidateID     string
	CandidateStatus string
	RequestStatus   string
	RequestOutcome  *Outcome
	NextAttemptAt   *time.Time
	BlockedReason   string
	Appointment     *Appointment
	PostAttempts    int
	Now             time.Time
	// ConsumeCredit is the durable credit decision for crash recovery. It is ignored by
	// the store's request write but is persisted in the attempt's finalization plan.
	ConsumeCredit bool
}

// CallControl is the durable operator dialing/kill switch. Absence means disabled.
type CallControl struct {
	DialingEnabled bool      `json:"dialing_enabled"`
	CancelActive   bool      `json:"cancel_active"`
	Actor          string    `json:"actor"`
	Reason         string    `json:"reason"`
	UpdatedAt      time.Time `json:"updated_at"`
}
