package local

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// localTranscriptStore extends the single-process callcard state with durable transcript
// segments. The local store is not a production system of record.
type localTranscriptStore struct{ s *Store }

var _ ports.TranscriptStore = (*localTranscriptStore)(nil)

// TranscriptStore returns the local transcript store view.
func (s *Store) TranscriptStore() ports.TranscriptStore { return &localTranscriptStore{s: s} }

func cloneTranscriptSegment(in domain.TranscriptSegment) domain.TranscriptSegment {
	out := in
	if in.TranslatedText != nil {
		v := *in.TranslatedText
		out.TranslatedText = &v
	}
	if in.TranslatedLanguage != nil {
		v := *in.TranslatedLanguage
		out.TranslatedLanguage = &v
	}
	if in.TranslatedAt != nil {
		v := *in.TranslatedAt
		out.TranslatedAt = &v
	}
	if in.RetentionExpiresAt != nil {
		v := *in.RetentionExpiresAt
		out.RetentionExpiresAt = &v
	}
	if in.TranslationLeaseUntil != nil {
		v := *in.TranslationLeaseUntil
		out.TranslationLeaseUntil = &v
	}
	return out
}

func validTranslationState(state domain.TranslationState) bool {
	switch state {
	case domain.TranslationNotNeeded, domain.TranslationPending, domain.TranslationReady,
		domain.TranslationFailed, domain.TranslationUnavailable:
		return true
	default:
		return false
	}
}

func validSpeaker(speaker domain.TranscriptSpeaker) bool {
	return speaker == domain.SpeakerAssistant || speaker == domain.SpeakerPractice
}

func (t *localTranscriptStore) AppendTranscriptSegment(ctx context.Context, in ports.TranscriptAppend) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	if in.RequestID == "" || in.CallID == "" || in.UserID == "" ||
		strings.TrimSpace(in.OriginalText) == "" || strings.TrimSpace(in.OriginalLanguage) == "" ||
		strings.TrimSpace(in.TargetLanguage) == "" || !validSpeaker(in.Speaker) ||
		!validTranslationState(in.TranslationState) {
		return domain.TranscriptSegment{}, ports.ErrInvalidInput
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = t.s.now()
	}
	occurred := in.OccurredAt.UTC()
	if occurred.IsZero() {
		occurred = now
	}
	t.s.callcardMu.Lock()
	defer t.s.callcardMu.Unlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return domain.TranscriptSegment{}, err
	}
	record, ok := state.Requests[string(in.RequestID)]
	if !ok || record.UserID != string(in.UserID) {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	attempt, ok := state.Attempts[string(in.CallID)]
	if !ok || attempt.RequestID != in.RequestID || attempt.UserID != in.UserID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	var next int64
	for _, entry := range state.Transcript {
		seg := entry.domain()
		if seg.RequestID == in.RequestID && seg.Seq > next {
			next = seg.Seq
		}
	}
	seq := next + 1
	segment := domain.TranscriptSegment{
		ID:                 domain.NewTranscriptSegmentID(),
		RequestID:          in.RequestID,
		CallID:             in.CallID,
		UserID:             in.UserID,
		Seq:                seq,
		Speaker:            in.Speaker,
		OriginalText:       in.OriginalText,
		OriginalLanguage:   in.OriginalLanguage,
		TargetLanguage:     in.TargetLanguage,
		TranslationState:   in.TranslationState,
		OccurredAt:         occurred,
		RetentionExpiresAt: in.RetentionExpiresAt,
		CreatedAt:          now,
	}
	state.Transcript[segment.ID] = newLocalTranscriptEntry(segment)
	if err := t.s.writeCallCardLocked(state); err != nil {
		return domain.TranscriptSegment{}, err
	}
	return cloneTranscriptSegment(segment), nil
}

func (t *localTranscriptStore) ListTranscriptSegments(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.s.callcardMu.RLock()
	defer t.s.callcardMu.RUnlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return nil, err
	}
	out := make([]domain.TranscriptSegment, 0)
	for _, entry := range state.Transcript {
		seg := entry.domain()
		if seg.UserID != userID || seg.RequestID != requestID {
			continue
		}
		if seg.RetentionExpiresAt != nil && !seg.RetentionExpiresAt.After(now) {
			continue
		}
		out = append(out, cloneTranscriptSegment(seg))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seq == out[j].Seq {
			return out[i].ID < out[j].ID
		}
		return out[i].Seq < out[j].Seq
	})
	return out, nil
}

func (t *localTranscriptStore) GetTranscriptCallContext(ctx context.Context, callID domain.CallID) (ports.TranscriptCallContext, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranscriptCallContext{}, err
	}
	t.s.callcardMu.RLock()
	defer t.s.callcardMu.RUnlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return ports.TranscriptCallContext{}, err
	}
	attempt, ok := state.Attempts[string(callID)]
	if !ok {
		return ports.TranscriptCallContext{}, ports.ErrNotFound
	}
	record, ok := state.Requests[string(attempt.RequestID)]
	if !ok || record.UserID != string(attempt.UserID) {
		return ports.TranscriptCallContext{}, ports.ErrNotFound
	}
	req := record.Request
	req.UserID = attempt.UserID
	return ports.TranscriptCallContext{Attempt: cloneAttempt(attempt), Request: req}, nil
}

func (t *localTranscriptStore) GetTranscriptRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	t.s.callcardMu.RLock()
	defer t.s.callcardMu.RUnlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local transcript: request %s: %w", requestID, ports.ErrNotFound)
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (t *localTranscriptStore) ListTranscriptCalls(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]ports.TranscriptCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.s.callcardMu.RLock()
	defer t.s.callcardMu.RUnlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return nil, err
	}
	out := make([]ports.TranscriptCall, 0)
	for _, attempt := range state.Attempts {
		if attempt.UserID != userID || attempt.RequestID != requestID {
			continue
		}
		out = append(out, ports.TranscriptCall{
			CallID: attempt.ID, CandidateID: attempt.CandidateID, Status: attempt.Status,
			StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt,
			TranscriptIncomplete: attempt.TranscriptIncomplete,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CallID < out[j].CallID })
	return out, nil
}

func (t *localTranscriptStore) ClaimPendingTranslations(ctx context.Context, now, leaseUntil time.Time, owner string, limit int) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(owner) == "" {
		return nil, ports.ErrInvalidInput
	}
	if limit <= 0 {
		limit = 16
	}
	t.s.callcardMu.Lock()
	defer t.s.callcardMu.Unlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return nil, err
	}
	pending := make([]domain.TranscriptSegment, 0)
	for _, entry := range state.Transcript {
		seg := entry.domain()
		if seg.TranslationState != domain.TranslationPending {
			continue
		}
		if seg.TranslationLeaseUntil != nil && seg.TranslationLeaseUntil.After(now) {
			continue
		}
		pending = append(pending, seg)
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].Seq == pending[j].Seq {
			return pending[i].ID < pending[j].ID
		}
		return pending[i].Seq < pending[j].Seq
	})
	if len(pending) > limit {
		pending = pending[:limit]
	}
	out := make([]domain.TranscriptSegment, 0, len(pending))
	for _, seg := range pending {
		seg.TranslationAttempts++
		seg.TranslationLeaseOwner = owner
		until := leaseUntil
		seg.TranslationLeaseUntil = &until
		state.Transcript[seg.ID] = newLocalTranscriptEntry(seg)
		out = append(out, cloneTranscriptSegment(seg))
	}
	if len(out) > 0 {
		if err := t.s.writeCallCardLocked(state); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *localTranscriptStore) CompleteTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	translatedText, translatedLanguage string, now time.Time) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	t.s.callcardMu.Lock()
	defer t.s.callcardMu.Unlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return domain.TranscriptSegment{}, err
	}
	entry, ok := state.Transcript[segmentID]
	if !ok {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	seg := entry.domain()
	if seg.UserID != userID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	if seg.TranslationState != domain.TranslationPending || seg.TranslationLeaseOwner != leaseOwner {
		return domain.TranscriptSegment{}, ports.ErrConflict
	}
	seg.TranslationState = domain.TranslationReady
	text := translatedText
	lang := translatedLanguage
	seg.TranslatedText = &text
	seg.TranslatedLanguage = &lang
	at := now.UTC()
	seg.TranslatedAt = &at
	seg.TranslationLeaseOwner = ""
	seg.TranslationLeaseUntil = nil
	state.Transcript[segmentID] = newLocalTranscriptEntry(seg)
	if err := t.s.writeCallCardLocked(state); err != nil {
		return domain.TranscriptSegment{}, err
	}
	return cloneTranscriptSegment(seg), nil
}

func (t *localTranscriptStore) FailTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	now time.Time, maxAttempts int, backoff time.Duration) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	t.s.callcardMu.Lock()
	defer t.s.callcardMu.Unlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return domain.TranscriptSegment{}, err
	}
	entry, ok := state.Transcript[segmentID]
	if !ok {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	seg := entry.domain()
	if seg.UserID != userID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	if seg.TranslationState != domain.TranslationPending || seg.TranslationLeaseOwner != leaseOwner {
		return domain.TranscriptSegment{}, ports.ErrConflict
	}
	seg.TranslationLeaseOwner = ""
	seg.TranslationLeaseUntil = nil
	if seg.TranslationAttempts >= maxAttempts {
		seg.TranslationState = domain.TranslationFailed
		seg.TranslatedText = nil
		seg.TranslatedLanguage = nil
	} else {
		seg.TranslationState = domain.TranslationPending
		if backoff > 0 {
			until := now.UTC().Add(backoff)
			seg.TranslationLeaseUntil = &until
		}
	}
	state.Transcript[segmentID] = newLocalTranscriptEntry(seg)
	if err := t.s.writeCallCardLocked(state); err != nil {
		return domain.TranscriptSegment{}, err
	}
	return cloneTranscriptSegment(seg), nil
}

func (t *localTranscriptStore) MarkTranscriptIncomplete(ctx context.Context, callID domain.CallID, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.s.callcardMu.Lock()
	defer t.s.callcardMu.Unlock()
	state, err := t.s.readCallCardLocked()
	if err != nil {
		return err
	}
	attempt, ok := state.Attempts[string(callID)]
	if !ok {
		return ports.ErrNotFound
	}
	if attempt.TranscriptIncomplete {
		return nil
	}
	attempt.TranscriptIncomplete = true
	state.Attempts[string(callID)] = attempt
	return t.s.writeCallCardLocked(state)
}
