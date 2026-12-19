package transcript

import (
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// SegmentView is the owner transcript projection. It never carries the owner ID,
// retention metadata or any pre-translation internal field.
type SegmentView struct {
	ID                 string                   `json:"id"`
	CallID             domain.CallID            `json:"call_id"`
	Seq                int64                    `json:"seq"`
	Speaker            domain.TranscriptSpeaker `json:"speaker"`
	OriginalText       string                   `json:"original_text"`
	OriginalLanguage   string                   `json:"original_language"`
	TranslatedText     *string                  `json:"translated_text,omitempty"`
	TranslatedLanguage *string                  `json:"translated_language,omitempty"`
	TranslationState   domain.TranslationState  `json:"translation_state"`
	OccurredAt         time.Time                `json:"occurred_at"`
}

func segmentView(s domain.TranscriptSegment) SegmentView {
	return SegmentView{
		ID: s.ID, CallID: s.CallID, Seq: s.Seq, Speaker: s.Speaker,
		OriginalText: s.OriginalText, OriginalLanguage: s.OriginalLanguage,
		TranslatedText: s.TranslatedText, TranslatedLanguage: s.TranslatedLanguage,
		TranslationState: s.TranslationState, OccurredAt: s.OccurredAt,
	}
}

// TranslationView is the incremental translation-state update. It never repeats the
// original text.
type TranslationView struct {
	SegmentID          string                  `json:"segment_id"`
	CallID             domain.CallID           `json:"call_id"`
	Seq                int64                   `json:"seq"`
	TranslationState   domain.TranslationState `json:"translation_state"`
	TranslatedText     *string                 `json:"translated_text,omitempty"`
	TranslatedLanguage *string                 `json:"translated_language,omitempty"`
	At                 time.Time               `json:"at"`
}

func translationView(s domain.TranscriptSegment, at time.Time) TranslationView {
	return TranslationView{
		SegmentID: s.ID, CallID: s.CallID, Seq: s.Seq,
		TranslationState: s.TranslationState, TranslatedText: s.TranslatedText,
		TranslatedLanguage: s.TranslatedLanguage, At: at,
	}
}

// CallView is the safe per-call summary. transcript_incomplete is a text-free marker
// for a capture-queue gap.
type CallView struct {
	CallID               domain.CallID            `json:"call_id"`
	CandidateID          string                   `json:"candidate_id"`
	Status               domain.CallAttemptStatus `json:"status"`
	StartedAt            *time.Time               `json:"started_at,omitempty"`
	FinishedAt           *time.Time               `json:"finished_at,omitempty"`
	TranscriptIncomplete bool                     `json:"transcript_incomplete"`
}

// Snapshot is the owner transcript read/snapshot payload.
type Snapshot struct {
	RequestID    domain.CallRequestID `json:"request_id"`
	CallLanguage string               `json:"call_language"`
	Locale       string               `json:"locale"`
	GeneratedAt  time.Time            `json:"generated_at"`
	Calls        []CallView           `json:"calls"`
	Segments     []SegmentView        `json:"segments"`
	NextSeq      int64                `json:"next_seq"`
}

func callView(c ports.TranscriptCall) CallView {
	return CallView{
		CallID: c.CallID, CandidateID: c.CandidateID, Status: c.Status,
		StartedAt: c.StartedAt, FinishedAt: c.FinishedAt, TranscriptIncomplete: c.TranscriptIncomplete,
	}
}
