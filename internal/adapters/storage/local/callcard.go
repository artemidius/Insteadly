package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.CallCardStore for development and browser fixtures. One JSON
// file holds cards and confirmed requests so confirmation is atomic in this adapter.
var _ ports.CallCardStore = (*Store)(nil)

type localCallCard struct {
	UserID string          `json:"user_id"`
	Card   domain.CallCard `json:"card"`
}

type localCallRequest struct {
	UserID  string             `json:"user_id"`
	Request domain.CallRequest `json:"request"`
}

type callCardState struct {
	Cards        map[string]localCallCard        `json:"cards"`
	Requests     map[string]localCallRequest     `json:"requests"`
	Attempts     map[string]domain.CallAttempt   `json:"attempts"`
	Appointments map[string]domain.Appointment   `json:"appointments"`
	Transcript   map[string]localTranscriptEntry `json:"transcript,omitempty"`
	Control      *domain.CallControl             `json:"control,omitempty"`
}

// localTranscriptEntry persists the owner and worker-internal fields that the owner
// projection deliberately hides (domain JSON tags). The local store is an internal
// single-process file, not the owner HTTP projection.
type localTranscriptEntry struct {
	Segment               domain.TranscriptSegment `json:"segment"`
	UserID                string                   `json:"user_id"`
	TargetLanguage        string                   `json:"target_language"`
	RetentionExpiresAt    *time.Time               `json:"retention_expires_at,omitempty"`
	TranslationAttempts   int                      `json:"translation_attempts"`
	TranslationLeaseOwner string                   `json:"translation_lease_owner,omitempty"`
	TranslationLeaseUntil *time.Time               `json:"translation_lease_until,omitempty"`
}

func newLocalTranscriptEntry(seg domain.TranscriptSegment) localTranscriptEntry {
	return localTranscriptEntry{
		Segment: seg, UserID: string(seg.UserID), TargetLanguage: seg.TargetLanguage,
		RetentionExpiresAt: seg.RetentionExpiresAt, TranslationAttempts: seg.TranslationAttempts,
		TranslationLeaseOwner: seg.TranslationLeaseOwner, TranslationLeaseUntil: seg.TranslationLeaseUntil,
	}
}

func (e localTranscriptEntry) domain() domain.TranscriptSegment {
	seg := e.Segment
	seg.UserID = domain.UserID(e.UserID)
	seg.TargetLanguage = e.TargetLanguage
	seg.RetentionExpiresAt = e.RetentionExpiresAt
	seg.TranslationAttempts = e.TranslationAttempts
	seg.TranslationLeaseOwner = e.TranslationLeaseOwner
	seg.TranslationLeaseUntil = e.TranslationLeaseUntil
	return seg
}

func (s *Store) callCardPath() string { return filepath.Join(s.dir, "callcard", "state.json") }

func (s *Store) readCallCardLocked() (callCardState, error) {
	state := callCardState{
		Cards:        map[string]localCallCard{},
		Requests:     map[string]localCallRequest{},
		Attempts:     map[string]domain.CallAttempt{},
		Appointments: map[string]domain.Appointment{},
		Transcript:   map[string]localTranscriptEntry{},
	}
	data, err := os.ReadFile(s.callCardPath())
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return callCardState{}, fmt.Errorf("local callcard: read: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return callCardState{}, fmt.Errorf("local callcard: decode: %w", err)
	}
	if state.Cards == nil {
		state.Cards = map[string]localCallCard{}
	}
	if state.Requests == nil {
		state.Requests = map[string]localCallRequest{}
	}
	if state.Attempts == nil {
		state.Attempts = map[string]domain.CallAttempt{}
	}
	if state.Appointments == nil {
		state.Appointments = map[string]domain.Appointment{}
	}
	if state.Transcript == nil {
		state.Transcript = map[string]localTranscriptEntry{}
	}
	return state, nil
}

func (s *Store) writeCallCardLocked(state callCardState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local callcard: encode: %w", err)
	}
	return writeAtomic(s.callCardPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// CreateCallCard stores a new draft. Server-owned status/revision are assigned by the
// core service; the store here enforces ownership, uniqueness and the draft invariant.
func (s *Store) CreateCallCard(ctx context.Context, card domain.CallCard) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	if card.UserID == "" || card.ID == "" {
		return domain.CallCard{}, fmt.Errorf("local callcard: owner and id are required")
	}
	if card.Status != domain.CallCardDraft || card.Revision < 1 {
		return domain.CallCard{}, fmt.Errorf("local callcard: create requires a draft revision")
	}
	s.callcardMu.Lock()
	defer s.callcardMu.Unlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return domain.CallCard{}, err
	}
	if _, exists := state.Cards[string(card.ID)]; exists {
		return domain.CallCard{}, fmt.Errorf("local callcard: %s: %w", card.ID, ports.ErrConflict)
	}
	state.Cards[string(card.ID)] = localCallCard{UserID: string(card.UserID), Card: card}
	if err := s.writeCallCardLocked(state); err != nil {
		return domain.CallCard{}, err
	}
	return card, nil
}

// GetCallCard returns one owner card; another user's card is ErrNotFound.
func (s *Store) GetCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	s.callcardMu.RLock()
	defer s.callcardMu.RUnlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return domain.CallCard{}, err
	}
	record, ok := state.Cards[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallCard{}, fmt.Errorf("local callcard: %s: %w", id, ports.ErrNotFound)
	}
	card := record.Card
	card.UserID = userID
	return card, nil
}

// ListCallCards returns the owner's cards newest first.
func (s *Store) ListCallCards(ctx context.Context, userID domain.UserID) ([]domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.callcardMu.RLock()
	defer s.callcardMu.RUnlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return nil, err
	}
	out := make([]domain.CallCard, 0)
	for _, record := range state.Cards {
		if record.UserID != string(userID) {
			continue
		}
		card := record.Card
		card.UserID = userID
		out = append(out, card)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// UpdateCallCard applies apply under the store lock, enforcing ownership, draft state
// and expected revision both before and after apply.
func (s *Store) UpdateCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, apply func(*domain.CallCard) error) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	s.callcardMu.Lock()
	defer s.callcardMu.Unlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return domain.CallCard{}, err
	}
	record, ok := state.Cards[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallCard{}, fmt.Errorf("local callcard: %s: %w", id, ports.ErrNotFound)
	}
	card := record.Card
	card.UserID = userID
	if card.Status != domain.CallCardDraft {
		return domain.CallCard{}, ports.ErrCardConfirmed
	}
	if card.Revision != expectedRevision {
		return domain.CallCard{}, ports.ErrCardChanged
	}
	before := card
	if err := apply(&card); err != nil {
		return domain.CallCard{}, err
	}
	if card.ID != before.ID || card.UserID != userID || card.Status != domain.CallCardDraft ||
		card.Revision != expectedRevision+1 {
		return domain.CallCard{}, ports.ErrCardChanged
	}
	state.Cards[string(id)] = localCallCard{UserID: string(userID), Card: card}
	if err := s.writeCallCardLocked(state); err != nil {
		return domain.CallCard{}, err
	}
	return card, nil
}

// ConfirmCallCard is the atomic confirm transaction: card, request, candidate snapshot
// and consent rows become visible together in one file write.
func (s *Store) ConfirmCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, docs []domain.LegalAcceptance, authorizedAt, now time.Time, makeRequest func(domain.CallCard) (domain.CallRequest, error)) (domain.CallRequest, domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	s.callcardMu.Lock()
	defer s.callcardMu.Unlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	record, ok := state.Cards[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("local callcard: %s: %w", id, ports.ErrNotFound)
	}
	card := record.Card
	card.UserID = userID
	if card.Revision != expectedRevision {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
	}
	if card.Status == domain.CallCardConfirmed {
		for _, reqRecord := range state.Requests {
			if reqRecord.Request.CardID == id && reqRecord.UserID == string(userID) {
				req := reqRecord.Request
				req.UserID = userID
				return req, card, nil
			}
		}
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
	}
	for _, reqRecord := range state.Requests {
		if reqRecord.Request.CardID == id {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("local callcard: request for card %s: %w", id, ports.ErrConflict)
		}
	}
	request, err := makeRequest(card)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	if request.UserID != userID || request.CardID != id || request.MarketID != card.MarketID {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("local callcard: invalid request")
	}
	if request.Locale == "" {
		// Match the Postgres confirmation and the 0007 backfill: the request's locale
		// is the confirmed card locale (Stage 4B translation target).
		request.Locale = card.Locale
	}
	request, err = s.attachCandidateLocked(request, card, now)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	authRow := domain.LegalAcceptance{
		DocumentID:    domain.AuthorizationConsentDocumentID,
		Version:       "attested",
		EffectiveDate: authorizedAt.UTC().Format("2006-01-02"),
		Locale:        card.Locale,
		AcceptedAt:    authorizedAt.UTC(),
	}
	request.Consents = append([]domain.LegalAcceptance{authRow}, docs...)
	card.Status = domain.CallCardConfirmed
	card.AuthorizationAttested = true
	card.ConsentSnapshot = append([]domain.LegalAcceptance(nil), docs...)
	card.ConfirmedAt = &now
	card.UpdatedAt = now
	state.Cards[string(id)] = localCallCard{UserID: string(userID), Card: card}
	request.UserID = userID
	state.Requests[string(request.ID)] = localCallRequest{UserID: string(userID), Request: request}
	if err := s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	return request, card, nil
}

// attachCandidateLocked freezes the reviewed practice snapshot for a specific-practice
// target. any_suitable gets no concrete candidate in 3A.
func (s *Store) attachCandidateLocked(request domain.CallRequest, card domain.CallCard, now time.Time) (domain.CallRequest, error) {
	if card.Target.Mode != domain.TargetSpecificPractice {
		request.Candidates = nil
		return request, nil
	}
	if card.Target.PracticeID == nil || *card.Target.PracticeID == "" {
		return domain.CallRequest{}, ports.ErrCardChanged
	}
	if len(request.Candidates) == 1 {
		candidate := request.Candidates[0]
		if candidate.ID != "" && candidate.PracticeID == *card.Target.PracticeID &&
			candidate.PracticeSnapshot.ID == candidate.PracticeID &&
			candidate.PracticeSnapshot.MarketID == card.MarketID {
			candidate.RequestID = request.ID
			if candidate.Status == "" {
				candidate.Status = "selected"
			}
			if candidate.CreatedAt.IsZero() {
				candidate.CreatedAt = now
			}
			request.Candidates = []domain.CallRequestCandidate{candidate}
			return request, nil
		}
	}
	s.directoryMu.RLock()
	practice, err := s.getPracticeLocked(*card.Target.PracticeID)
	s.directoryMu.RUnlock()
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.CallRequest{}, ports.ErrCardChanged
		}
		return domain.CallRequest{}, err
	}
	request.Candidates = append([]domain.CallRequestCandidate(nil), domain.CallRequestCandidate{
		ID:               domain.NewCallRequestCandidateID(),
		RequestID:        request.ID,
		PracticeID:       practice.ID,
		PracticeSnapshot: practice,
		Status:           "selected",
		CreatedAt:        now,
	})
	return request, nil
}

// GetCallRequest returns one owner request with its candidates.
func (s *Store) GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	s.callcardMu.RLock()
	defer s.callcardMu.RUnlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local callrequest: %s: %w", id, ports.ErrNotFound)
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

// ListCallRequests returns the owner's requests newest first.
func (s *Store) ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.callcardMu.RLock()
	defer s.callcardMu.RUnlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return nil, err
	}
	out := make([]domain.CallRequest, 0)
	for _, record := range state.Requests {
		if record.UserID != string(userID) {
			continue
		}
		req := record.Request
		req.UserID = userID
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConfirmedAt.Equal(out[j].ConfirmedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].ConfirmedAt.After(out[j].ConfirmedAt)
	})
	return out, nil
}
