package ports

import (
	"context"
	"errors"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Translation adapter errors. They are safe codes: adapters never include provider
// bodies, request metadata or utterance text.
var (
	ErrTranslatorUnavailable     = errors.New("translator unavailable")
	ErrTranslatorInvalidResponse = errors.New("translator invalid response")
)

// Translator translates one utterance and language pair. It never receives owner,
// patient, phone, request metadata, transcript history, prompt or tool data.
type Translator interface {
	Translate(ctx context.Context, in TranslateInput) (TranslateResult, error)
}

// TranslateInput is the complete input to a translation provider.
type TranslateInput struct {
	Text, SourceLanguage, TargetLanguage string
}

// TranslateResult is the validated translated utterance.
type TranslateResult struct {
	Text string
}

// TranscriptUtterance is the opaque final-utterance record an engine emits. The sink
// resolves the call/request/owner/consent/locale server-side and never trusts a client.
type TranscriptUtterance struct {
	CallID  domain.CallID
	Speaker domain.TranscriptSpeaker
	Text    string
	At      time.Time
}

// TranscriptSink is the optional, non-blocking engine seam. Implementations must return
// promptly (bounded or dropped enqueue) and must never stall the voice loop.
type TranscriptSink interface {
	EmitTranscript(TranscriptUtterance)
}

// TranscriptAppend is the owner-scoped append input. The store allocates the per-request
// sequence and the segment ID atomically and enforces the call/request/owner links.
type TranscriptAppend struct {
	RequestID          domain.CallRequestID
	CallID             domain.CallID
	UserID             domain.UserID
	Speaker            domain.TranscriptSpeaker
	OriginalText       string
	OriginalLanguage   string
	TargetLanguage     string
	TranslationState   domain.TranslationState
	OccurredAt         time.Time
	RetentionExpiresAt *time.Time
	Now                time.Time
}

// TranscriptCallContext resolves a call attempt to its request and owner. A legacy
// order ID or unknown call returns ports.ErrNotFound.
type TranscriptCallContext struct {
	Attempt domain.CallAttempt
	Request domain.CallRequest
}

// TranscriptCall is the safe per-call summary in a transcript snapshot.
type TranscriptCall struct {
	CallID               domain.CallID
	CandidateID          string
	Status               domain.CallAttemptStatus
	StartedAt            *time.Time
	FinishedAt           *time.Time
	TranscriptIncomplete bool
}

// TranscriptStore persists owner-scoped transcript segments and drives translation
// state with durable leases. It never stores audio and never mutates the original text.
type TranscriptStore interface {
	AppendTranscriptSegment(ctx context.Context, in TranscriptAppend) (domain.TranscriptSegment, error)
	ListTranscriptSegments(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) ([]domain.TranscriptSegment, error)
	GetTranscriptCallContext(ctx context.Context, callID domain.CallID) (TranscriptCallContext, error)
	GetTranscriptRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (domain.CallRequest, error)
	ListTranscriptCalls(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]TranscriptCall, error)
	ClaimPendingTranslations(ctx context.Context, now, leaseUntil time.Time, owner string, limit int) ([]domain.TranscriptSegment, error)
	CompleteTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
		translatedText, translatedLanguage string, now time.Time) (domain.TranscriptSegment, error)
	FailTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
		now time.Time, maxAttempts int, backoff time.Duration) (domain.TranscriptSegment, error)
	MarkTranscriptIncomplete(ctx context.Context, callID domain.CallID, now time.Time) error
}

// TranscriptStoreFactory is implemented by storage adapters that own transcript state.
type TranscriptStoreFactory interface {
	TranscriptStore() TranscriptStore
}
