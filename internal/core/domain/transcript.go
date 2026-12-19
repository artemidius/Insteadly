package domain

import "time"

// TranscriptSpeaker identifies who produced one captured final utterance.
type TranscriptSpeaker string

const (
	SpeakerAssistant TranscriptSpeaker = "assistant"
	SpeakerPractice  TranscriptSpeaker = "practice"
)

// TranslationState is the translation lifecycle of one transcript segment. It is
// independent of the immutable original text.
type TranslationState string

const (
	TranslationNotNeeded   TranslationState = "not_needed"
	TranslationPending     TranslationState = "pending"
	TranslationReady       TranslationState = "ready"
	TranslationFailed      TranslationState = "failed"
	TranslationUnavailable TranslationState = "unavailable"
)

// TranscriptSegment is one captured final utterance owned by a call request. It is
// owner health data: no audio, tool payload, prompt or model reasoning is stored.
type TranscriptSegment struct {
	ID                 string            `json:"id"`
	RequestID          CallRequestID     `json:"request_id"`
	CallID             CallID            `json:"call_id"`
	UserID             UserID            `json:"-"`
	Seq                int64             `json:"seq"`
	Speaker            TranscriptSpeaker `json:"speaker"`
	OriginalText       string            `json:"original_text"`
	OriginalLanguage   string            `json:"original_language"`
	TargetLanguage     string            `json:"-"`
	TranslatedText     *string           `json:"translated_text,omitempty"`
	TranslatedLanguage *string           `json:"translated_language,omitempty"`
	TranslationState   TranslationState  `json:"translation_state"`
	// TranslationAttempts and the lease fields are durable worker internals. They are
	// never part of an owner projection or event.
	TranslationAttempts   int        `json:"-"`
	TranslationLeaseOwner string     `json:"-"`
	TranslationLeaseUntil *time.Time `json:"-"`
	OccurredAt            time.Time  `json:"occurred_at"`
	TranslatedAt          *time.Time `json:"translated_at,omitempty"`
	RetentionExpiresAt    *time.Time `json:"-"`
	CreatedAt             time.Time  `json:"created_at"`
}
