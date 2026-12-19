package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var _ ports.CallStore = (*Store)(nil)

const attemptColumns = `id, request_id, user_id, candidate_id, practice_id, attempt_number,
	status, outcome, dial_practice, language_pack, stt_language, tts_voice, market_timezone,
	connected_at, runner_error, credit_reservation_id, finalization_state, finalization_plan,
	scheduled_for, started_at, finished_at, captured, created_at, updated_at, transcript_incomplete`

// CallStore returns the Stage 4A orchestration store view.
func (s *Store) CallStore() ports.CallStore { return s }

// CallAttemptStore returns the engine OrderStore projection over call_attempts.
func (s *Store) CallAttemptStore() ports.CallAttemptStore { return &attemptEngineStore{store: s} }

func scanAttempt(row rowScanner) (domain.CallAttempt, error) {
	var (
		a                    domain.CallAttempt
		id, reqID            string
		userID               string
		candidateID          string
		practiceID           string
		number               int32
		status               string
		outcome              []byte
		dialPractice         []byte
		languagePack         string
		sttLanguage          string
		ttsVoice             string
		marketTimezone       string
		connectedAt          sql.NullTime
		runnerError          bool
		reservation          sql.NullString
		finalization         string
		finalizationPlan     []byte
		scheduledFor         time.Time
		startedAt            sql.NullTime
		finishedAt           sql.NullTime
		captured             []byte
		createdAt            time.Time
		updatedAt            time.Time
		transcriptIncomplete bool
	)
	if err := row.Scan(&id, &reqID, &userID, &candidateID, &practiceID, &number, &status,
		&outcome, &dialPractice, &languagePack, &sttLanguage, &ttsVoice, &marketTimezone,
		&connectedAt, &runnerError, &reservation, &finalization, &finalizationPlan, &scheduledFor, &startedAt,
		&finishedAt, &captured, &createdAt, &updatedAt, &transcriptIncomplete); err != nil {
		return domain.CallAttempt{}, err
	}
	a = domain.CallAttempt{
		ID:                   domain.CallID(id),
		RequestID:            domain.CallRequestID(reqID),
		UserID:               domain.UserID(userID),
		CandidateID:          candidateID,
		PracticeID:           domain.PracticeID(practiceID),
		AttemptNumber:        int(number),
		Status:               domain.CallAttemptStatus(status),
		LanguagePack:         languagePack,
		STTLanguage:          sttLanguage,
		TTSVoice:             ttsVoice,
		MarketTimezone:       marketTimezone,
		RunnerError:          runnerError,
		TranscriptIncomplete: transcriptIncomplete,
		FinalizationState:    finalization,
		ScheduledFor:         scheduledFor,
		CreatedAt:            createdAt,
		UpdatedAt:            updatedAt,
	}
	if err := json.Unmarshal(dialPractice, &a.DialPractice); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: decode attempt dial practice: %w", err)
	}
	if len(finalizationPlan) > 0 {
		var plan domain.AttemptFinalization
		if err := json.Unmarshal(finalizationPlan, &plan); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: decode attempt finalization plan: %w", err)
		}
		a.FinalizationPlan = &plan
	}
	if len(outcome) > 0 {
		var out domain.Outcome
		if err := json.Unmarshal(outcome, &out); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: decode attempt outcome: %w", err)
		}
		a.Outcome = &out
	}
	if len(captured) > 0 {
		if err := json.Unmarshal(captured, &a.Captured); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: decode attempt captured: %w", err)
		}
	}
	if connectedAt.Valid {
		t := connectedAt.Time.UTC()
		a.ConnectedAt = &t
	}
	if reservation.Valid {
		id := domain.CreditReservationID(reservation.String)
		a.CreditReservationID = &id
	}
	if startedAt.Valid {
		t := startedAt.Time.UTC()
		a.StartedAt = &t
	}
	if finishedAt.Valid {
		t := finishedAt.Time.UTC()
		a.FinishedAt = &t
	}
	return a, nil
}

func (s *Store) GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	a, err := scanAttempt(s.pool.QueryRow(ctx,
		`SELECT `+attemptColumns+` FROM call_attempts WHERE id = $1`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallAttempt{}, fmt.Errorf("postgres: attempt %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: get attempt: %w", err)
	}
	return a, nil
}

func attemptTransitionAllowed(from, to domain.CallAttemptStatus) bool {
	if from == to {
		return true
	}
	switch from {
	case domain.AttemptPreparing:
		return to == domain.AttemptScheduled || to == domain.AttemptCancelled
	case domain.AttemptScheduled:
		return to == domain.AttemptDialing || to == domain.AttemptCancelled || to == domain.AttemptFinished
	case domain.AttemptDialing:
		return to == domain.AttemptRinging || to == domain.AttemptFinished || to == domain.AttemptCancelled
	case domain.AttemptRinging:
		return to == domain.AttemptInCall || to == domain.AttemptFinished
	case domain.AttemptInCall:
		return to == domain.AttemptFinished
	default:
		return false
	}
}

func requestTransitionAllowed(from, to string) bool {
	switch from {
	case domain.RequestConfirmed:
		return to == domain.RequestScheduled || to == domain.RequestNeedsCredits ||
			to == domain.RequestCompleted || to == domain.RequestCancelled
	case domain.RequestNeedsCredits:
		return to == domain.RequestScheduled || to == domain.RequestCompleted ||
			to == domain.RequestCancelled
	case domain.RequestScheduled:
		return to == domain.RequestCalling || to == domain.RequestNeedsCredits ||
			to == domain.RequestCompleted || to == domain.RequestCancelled
	case domain.RequestCalling:
		return to == domain.RequestNeedsCredits || to == domain.RequestCompleted
	default:
		return false
	}
}

// UpdateAttempt atomically applies fn to one attempt and persists the allowed engine
// transitions, captured fields and connection evidence.
func (s *Store) UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: update attempt begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := scanAttempt(tx.QueryRow(ctx,
		`SELECT `+attemptColumns+` FROM call_attempts WHERE id = $1 FOR UPDATE`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallAttempt{}, fmt.Errorf("postgres: attempt %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: lock attempt: %w", err)
	}
	a := before
	if err := fn(&a); err != nil {
		return domain.CallAttempt{}, err
	}
	if a.ID != id {
		return domain.CallAttempt{}, fmt.Errorf("postgres: attempt id changed")
	}
	if !attemptTransitionAllowed(before.Status, a.Status) {
		return domain.CallAttempt{}, fmt.Errorf("postgres: attempt %s: %w: %s -> %s", id, domain.ErrInvalidTransition, before.Status, a.Status)
	}
	if a.Status != before.Status && a.Status != domain.AttemptCancelled {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
			WHERE request_id = $1 AND id <> $2 AND status IN ('preparing','scheduled','dialing','ringing','in_call'))`,
			string(a.RequestID), string(id)).Scan(&exists); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: active attempt check: %w", err)
		}
		if exists {
			return domain.CallAttempt{}, fmt.Errorf("postgres: active attempt exists: %w", ports.ErrConflict)
		}
	}
	if a.CreditReservationID != nil {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
			WHERE id <> $1 AND credit_reservation_id = $2)`, string(id), string(*a.CreditReservationID)).Scan(&exists); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: reservation link check: %w", err)
		}
		if exists {
			return domain.CallAttempt{}, fmt.Errorf("postgres: reservation already linked: %w", ports.ErrConflict)
		}
	}
	now := time.Now().UTC()
	if before.Status == domain.AttemptScheduled && a.Status == domain.AttemptDialing && a.StartedAt == nil {
		a.StartedAt = &now
		if _, err := tx.Exec(ctx, `UPDATE call_requests SET attempt_count = attempt_count + 1, updated_at = $2
			WHERE id = $1`, string(a.RequestID), now); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: increment attempts: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE call_request_candidates SET attempt_count = attempt_count + 1
			WHERE id = $1 AND request_id = $2`, a.CandidateID, string(a.RequestID)); err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: increment candidate attempts: %w", err)
		}
	}
	if a.Status == domain.AttemptInCall && a.ConnectedAt == nil {
		a.ConnectedAt = &now
	}
	if a.Status == domain.AttemptFinished && a.FinishedAt == nil {
		a.FinishedAt = &now
	}
	outcomeJSON, err := encodeOutcomeJSON(a.Outcome)
	if err != nil {
		return domain.CallAttempt{}, err
	}
	dialJSON, err := json.Marshal(a.DialPractice)
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: encode dial practice: %w", err)
	}
	capturedJSON := []byte("{}")
	if len(a.Captured) > 0 {
		capturedJSON, err = json.Marshal(a.Captured)
		if err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: encode captured: %w", err)
		}
	}
	var reservationID *string
	if a.CreditReservationID != nil {
		v := string(*a.CreditReservationID)
		reservationID = &v
	}
	var planJSON []byte
	if a.FinalizationPlan != nil {
		planJSON, err = json.Marshal(a.FinalizationPlan)
		if err != nil {
			return domain.CallAttempt{}, fmt.Errorf("postgres: encode finalization plan: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE call_attempts SET status=$2, outcome=$3, dial_practice=$4,
		connected_at=$5, runner_error=$6, credit_reservation_id=$7, finalization_state=$8,
		finalization_plan=$9, scheduled_for=$10, started_at=$11, finished_at=$12,
		captured=$13, updated_at=$14 WHERE id=$1`, string(id), string(a.Status), outcomeJSON, dialJSON, a.ConnectedAt,
		a.RunnerError, reservationID, a.FinalizationState, planJSON, a.ScheduledFor, a.StartedAt,
		a.FinishedAt, capturedJSON, now); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: update attempt: %w", mapCreditConflict(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: update attempt commit: %w", err)
	}
	a.UpdatedAt = now
	return a, nil
}

func encodeOutcomeJSON(out *domain.Outcome) ([]byte, error) {
	if out == nil {
		return nil, nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("postgres: encode outcome: %w", err)
	}
	return data, nil
}

func (s *Store) ListDueRequests(ctx context.Context, now time.Time, limit int) ([]domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE status IN ('confirmed','needs_credits','scheduled')
		  AND (lease_until IS NULL OR lease_until <= $1)
		  AND (next_attempt_at IS NULL OR next_attempt_at <= $1)
		ORDER BY COALESCE(next_attempt_at, confirmed_at), id LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list due requests: %w", err)
	}
	defer rows.Close()
	var out []domain.CallRequest
	for rows.Next() {
		req, err := scanCallRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan due request: %w", err)
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func requestDue(req domain.CallRequest, now time.Time) bool {
	if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
		return false
	}
	switch req.Status {
	case domain.RequestConfirmed, domain.RequestNeedsCredits, domain.RequestScheduled:
		return req.NextAttemptAt == nil || !req.NextAttemptAt.After(now)
	default:
		return false
	}
}

func (s *Store) ClaimRequest(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	if strings.TrimSpace(owner) == "" {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: claim request begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx,
		`SELECT `+callRequestColumns+` FROM call_requests WHERE id = $1 FOR UPDATE`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	now := time.Now().UTC()
	if !requestDue(req, now) {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET lease_owner=$2, lease_until=$3, updated_at=$4
		WHERE id=$1`, string(id), owner, until, now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: claim request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: claim request commit: %w", err)
	}
	req.LeaseOwner = owner
	req.LeaseUntil = &until
	return req, nil
}

func (s *Store) ReleaseRequestLease(ctx context.Context, id domain.CallRequestID, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE call_requests SET lease_owner='', lease_until=NULL, updated_at=now()
		WHERE id=$1 AND lease_owner=$2`, string(id), owner)
	if err != nil {
		return fmt.Errorf("postgres: release request lease: %w", err)
	}
	return nil
}

func (s *Store) RenewRequestLease(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE call_requests SET lease_until=$3, updated_at=now()
		WHERE id=$1 AND lease_owner=$2`, string(id), owner, until)
	if err != nil {
		return fmt.Errorf("postgres: renew request lease: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotEligible
	}
	return nil
}

func (s *Store) CreateAttempt(ctx context.Context, a domain.CallAttempt) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	if a.ID == "" || a.RequestID == "" || a.UserID == "" || a.CandidateID == "" || a.AttemptNumber < 1 {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	if a.Status == "" {
		a.Status = domain.AttemptPreparing
	}
	if a.Status != domain.AttemptPreparing {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: create attempt begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE request_id=$1 AND status IN ('preparing','scheduled','dialing','ringing','in_call'))`,
		string(a.RequestID)).Scan(&exists); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: active attempt check: %w", err)
	}
	if exists {
		return domain.CallAttempt{}, ports.ErrConflict
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_request_candidates
		WHERE id=$1 AND request_id=$2 AND practice_id=$3)`,
		a.CandidateID, string(a.RequestID), string(a.PracticeID)).Scan(&exists); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: candidate check: %w", err)
	}
	if !exists {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	dialJSON, err := json.Marshal(a.DialPractice)
	if err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: encode dial practice: %w", err)
	}
	now := time.Now().UTC()
	a.FinalizationState = "pending"
	a.CreatedAt = now
	a.UpdatedAt = now
	if _, err := tx.Exec(ctx, `INSERT INTO call_attempts (`+attemptColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)`,
		string(a.ID), string(a.RequestID), string(a.UserID), a.CandidateID, string(a.PracticeID),
		a.AttemptNumber, string(a.Status), nil, dialJSON, a.LanguagePack, a.STTLanguage,
		a.TTSVoice, a.MarketTimezone, a.ConnectedAt, a.RunnerError,
		nil, a.FinalizationState, nil, a.ScheduledFor, a.StartedAt, a.FinishedAt, []byte("{}"), now, now, a.TranscriptIncomplete); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: create attempt: %w", mapCreditConflict(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallAttempt{}, fmt.Errorf("postgres: create attempt commit: %w", err)
	}
	return a, nil
}

func (s *Store) ListCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallRequestCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := s.GetCallRequest(ctx, userID, requestID)
	if err != nil {
		return nil, err
	}
	out := append([]domain.CallRequestCandidate(nil), req.Candidates...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *Store) SaveCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, practices []domain.Practice) ([]domain.CallRequestCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("postgres: save candidates begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(requestID), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("postgres: request %s: %w", requestID, ports.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("postgres: lock request: %w", err)
	}
	var existing []domain.CallRequestCandidate
	rows, err := tx.Query(ctx, `SELECT id, practice_id, practice_snapshot, status, position, attempt_count, created_at
		FROM call_request_candidates WHERE request_id=$1 ORDER BY position, id`, string(requestID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list candidates: %w", err)
	}
	for rows.Next() {
		var c domain.CallRequestCandidate
		var id, practiceID, status string
		var snapshot []byte
		var position, attempts int32
		var createdAt time.Time
		if err := rows.Scan(&id, &practiceID, &snapshot, &status, &position, &attempts, &createdAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("postgres: scan candidate: %w", err)
		}
		if err := json.Unmarshal(snapshot, &c.PracticeSnapshot); err != nil {
			rows.Close()
			return nil, fmt.Errorf("postgres: decode candidate: %w", err)
		}
		c.ID, c.RequestID, c.PracticeID = id, requestID, domain.PracticeID(practiceID)
		c.Status, c.Position, c.AttemptCount, c.CreatedAt = status, int(position), int(attempts), createdAt
		existing = append(existing, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		_ = req
		return existing, nil
	}
	now := time.Now().UTC()
	var out []domain.CallRequestCandidate
	for i, p := range practices {
		snapshot, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("postgres: encode candidate: %w", err)
		}
		c := domain.CallRequestCandidate{
			ID: domain.NewCallRequestCandidateID(), RequestID: requestID, PracticeID: p.ID,
			PracticeSnapshot: p, Status: domain.CandidateSelected, Position: i + 1, CreatedAt: now,
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_request_candidates
			(id, request_id, practice_id, practice_snapshot, status, position, attempt_count, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,0,$7)`, c.ID, string(requestID), string(p.ID), snapshot,
			c.Status, c.Position, now); err != nil {
			return nil, fmt.Errorf("postgres: insert candidate: %w", mapCreditConflict(err))
		}
		out = append(out, c)
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET updated_at=$2 WHERE id=$1`, string(requestID), now); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("postgres: save candidates commit: %w", err)
	}
	return out, nil
}

func (s *Store) UpdateCandidateStatus(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, candidateID, status string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if status != domain.CandidateSelected && status != domain.CandidateActive && status != domain.CandidateExhausted &&
		status != domain.CandidateBooked && status != domain.CandidateCallback && status != domain.CandidateSkipped {
		return ports.ErrInvalidInput
	}
	tag, err := s.pool.Exec(ctx, `UPDATE call_request_candidates c SET status=$3
		FROM call_requests r WHERE c.request_id=r.id AND c.request_id=$1 AND r.user_id=$2 AND c.id=$4`,
		string(requestID), string(userID), status, candidateID)
	if err != nil {
		return fmt.Errorf("postgres: update candidate status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotFound
	}
	return nil
}

func (s *Store) ScheduleAttempt(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, attemptID domain.CallID, reservationID domain.CreditReservationID, scheduledFor, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: schedule attempt begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(requestID), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", requestID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	if req.Status != domain.RequestConfirmed && req.Status != domain.RequestNeedsCredits || req.CancelRequestedAt != nil {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	a, err := scanAttempt(tx.QueryRow(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE id=$1 AND request_id=$2 AND user_id=$3 FOR UPDATE`,
		string(attemptID), string(requestID), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: attempt %s: %w", attemptID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock attempt: %w", err)
	}
	if a.Status != domain.AttemptPreparing || reservationID == "" {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE id<>$1 AND credit_reservation_id=$2)`, string(attemptID), string(reservationID)).Scan(&exists); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: reservation check: %w", err)
	}
	if exists {
		return domain.CallRequest{}, ports.ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE call_attempts SET status=$2, credit_reservation_id=$3,
		scheduled_for=$4, updated_at=$5 WHERE id=$1`, string(attemptID), string(domain.AttemptScheduled),
		string(reservationID), scheduledFor, now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: schedule attempt: %w", mapCreditConflict(err))
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET status=$2, next_attempt_at=$3,
		blocked_reason='', updated_at=$4 WHERE id=$1`, string(requestID), domain.RequestScheduled,
		scheduledFor, now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: schedule request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: schedule attempt commit: %w", err)
	}
	req.Status = domain.RequestScheduled
	req.NextAttemptAt = &scheduledFor
	req.BlockedReason = ""
	req.UpdatedAt = now
	return req, nil
}

func (s *Store) MarkCalling(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: mark calling begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(requestID), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", requestID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	if req.Status != domain.RequestScheduled || req.CancelRequestedAt != nil {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE request_id=$1 AND status='scheduled' AND credit_reservation_id IS NOT NULL)`,
		string(requestID)).Scan(&exists); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: calling attempt check: %w", err)
	}
	if !exists {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET status=$2, updated_at=$3 WHERE id=$1`,
		string(requestID), domain.RequestCalling, now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: mark calling: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: mark calling commit: %w", err)
	}
	req.Status = domain.RequestCalling
	req.UpdatedAt = now
	return req, nil
}

func (s *Store) DeferRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID, next time.Time, blockedReason string, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE call_requests SET next_attempt_at=$3, blocked_reason=$4, updated_at=$5
		WHERE id=$1 AND user_id=$2 AND status IN ('confirmed','needs_credits','scheduled')`,
		string(id), string(userID), next, blockedReason, now)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: defer request: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetCallRequest(ctx, userID, id); err != nil {
			return domain.CallRequest{}, err
		}
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	return s.GetCallRequest(ctx, userID, id)
}

func (s *Store) CompleteRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID, outcome domain.Outcome, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	outcomeJSON, err := encodeOutcomeJSON(&outcome)
	if err != nil {
		return domain.CallRequest{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: complete request begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	if !requestTransitionAllowed(req.Status, domain.RequestCompleted) {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET status='completed', outcome=$2,
		completed_at=$3, next_attempt_at=NULL, blocked_reason='', cancel_requested_at=NULL,
		updated_at=$4 WHERE id=$1`, string(id), outcomeJSON, now, now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: complete request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: complete request commit: %w", err)
	}
	req.Status, req.Outcome, req.CompletedAt, req.UpdatedAt = domain.RequestCompleted, &outcome, &now, now
	req.NextAttemptAt, req.BlockedReason, req.CancelRequestedAt = nil, "", nil
	return req, nil
}

func (s *Store) FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	if in.AttemptID == "" || in.RequestID == "" || in.UserID == "" {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	if in.Now.IsZero() {
		in.Now = time.Now().UTC()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: finalize attempt begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(in.RequestID), string(in.UserID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", in.RequestID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	a, err := scanAttempt(tx.QueryRow(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE id=$1 AND request_id=$2 AND user_id=$3 FOR UPDATE`,
		string(in.AttemptID), string(in.RequestID), string(in.UserID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: attempt %s: %w", in.AttemptID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock attempt: %w", err)
	}
	if a.FinalizationState == "finalized" {
		return req, nil
	}
	if in.CandidateID != "" && in.CandidateID != a.CandidateID {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	if in.RequestStatus != "" && !requestTransitionAllowed(req.Status, in.RequestStatus) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request transition %s -> %s: %w", req.Status, in.RequestStatus, domain.ErrInvalidTransition)
	}
	if in.Appointment != nil {
		if req.Status != domain.RequestCalling && req.Status != domain.RequestScheduled {
			return domain.CallRequest{}, ports.ErrNotEligible
		}
		if in.Appointment.RequestID != in.RequestID || in.Appointment.UserID != in.UserID {
			return domain.CallRequest{}, ports.ErrInvalidInput
		}
		if in.Appointment.ID == "" {
			in.Appointment.ID = domain.NewAppointmentID()
		}
		in.Appointment.CreatedAt, in.Appointment.UpdatedAt = in.Now, in.Now
		if in.Appointment.Status == "" {
			in.Appointment.Status = "confirmed"
		}
		var doctorID *string
		if in.Appointment.DoctorID != nil {
			v := string(*in.Appointment.DoctorID)
			doctorID = &v
		}
		if _, err := tx.Exec(ctx, `INSERT INTO appointments
			(id, user_id, request_id, candidate_id, practice_id, doctor_id, doctor_name, starts_at,
			 ends_at, timezone, confirmation_reference, source_call_id, status, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			string(in.Appointment.ID), string(in.UserID), string(in.RequestID),
			in.Appointment.CandidateID, string(in.Appointment.PracticeID), doctorID,
			in.Appointment.DoctorName, in.Appointment.StartsAt, in.Appointment.EndsAt,
			in.Appointment.Timezone, in.Appointment.ConfirmationReference,
			nullableCallID(in.Appointment.SourceCallID), in.Appointment.Status, in.Now, in.Now); err != nil {
			return domain.CallRequest{}, fmt.Errorf("postgres: insert appointment: %w", mapCreditConflict(err))
		}
	}
	if in.CandidateStatus != "" {
		if _, err := tx.Exec(ctx, `UPDATE call_request_candidates SET status=$3
			WHERE id=$1 AND request_id=$2`, a.CandidateID, string(in.RequestID), in.CandidateStatus); err != nil {
			return domain.CallRequest{}, fmt.Errorf("postgres: update candidate: %w", err)
		}
	}
	nextOutcome := req.Outcome
	switch in.RequestStatus {
	case domain.RequestNeedsCredits:
		if _, err := tx.Exec(ctx, `UPDATE call_requests SET status='needs_credits', outcome=NULL,
			next_attempt_at=$2, blocked_reason=$3, completed_at=NULL,
			updated_at=$4 WHERE id=$1`, string(in.RequestID), in.NextAttemptAt, in.BlockedReason, in.Now); err != nil {
			return domain.CallRequest{}, fmt.Errorf("postgres: retry request: %w", err)
		}
		req.Status, req.Outcome, req.NextAttemptAt, req.BlockedReason = domain.RequestNeedsCredits, nil, in.NextAttemptAt, in.BlockedReason
		req.CompletedAt = nil
	case domain.RequestCompleted:
		if in.RequestOutcome == nil {
			return domain.CallRequest{}, ports.ErrInvalidInput
		}
		nextOutcome = in.RequestOutcome
		outcomeJSON, err := encodeOutcomeJSON(in.RequestOutcome)
		if err != nil {
			return domain.CallRequest{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE call_requests SET status='completed', outcome=$2,
			completed_at=$3, next_attempt_at=NULL, blocked_reason='', cancel_requested_at=NULL,
			updated_at=$3 WHERE id=$1`, string(in.RequestID), outcomeJSON, in.Now); err != nil {
			return domain.CallRequest{}, fmt.Errorf("postgres: complete request: %w", err)
		}
		req.Status, req.Outcome, req.CompletedAt = domain.RequestCompleted, in.RequestOutcome, &in.Now
		req.NextAttemptAt, req.BlockedReason, req.CancelRequestedAt = nil, "", nil
	}
	req.Outcome = nextOutcome
	if in.PostAttempts > req.Attempts {
		if _, err := tx.Exec(ctx, `UPDATE call_requests SET attempt_count=$2 WHERE id=$1`,
			string(in.RequestID), in.PostAttempts); err != nil {
			return domain.CallRequest{}, err
		}
		req.Attempts = in.PostAttempts
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET updated_at=$2 WHERE id=$1`,
		string(in.RequestID), in.Now); err != nil {
		return domain.CallRequest{}, err
	}
	finalStatus := a.Status
	switch a.Status {
	case domain.AttemptPreparing, domain.AttemptScheduled:
		finalStatus = domain.AttemptCancelled
	case domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall:
		finalStatus = domain.AttemptFinished
	}
	var finishedAt *time.Time
	if finalStatus == domain.AttemptFinished {
		finishedAt = &in.Now
	}
	if _, err := tx.Exec(ctx, `UPDATE call_attempts SET status=$2, finished_at=COALESCE(finished_at,$3),
		finalization_state='finalized', updated_at=$4 WHERE id=$1`,
		string(in.AttemptID), string(finalStatus), finishedAt, in.Now); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: finalize attempt: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: finalize attempt commit: %w", err)
	}
	req.UpdatedAt = in.Now
	return req, nil
}

func nullableCallID(id *domain.CallID) *string {
	if id == nil {
		return nil
	}
	v := string(*id)
	return &v
}

func (s *Store) CancelRequestPreDial(ctx context.Context, userID domain.UserID, id domain.CallRequestID, actor string, now time.Time) (domain.CallRequest, *domain.CreditReservationID, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: cancel request begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: request %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: lock request: %w", err)
	}
	if req.Status == domain.RequestCancelled {
		return req, nil, nil
	}
	if req.Status == domain.RequestCompleted {
		return domain.CallRequest{}, nil, ports.ErrConflict
	}
	if req.Status == domain.RequestCalling {
		return domain.CallRequest{}, nil, ports.ErrNotEligible
	}
	var crediting bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE request_id=$1 AND finalization_state='crediting')`, string(id)).Scan(&crediting); err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: crediting attempt check: %w", err)
	}
	if crediting {
		return domain.CallRequest{}, nil, ports.ErrConflict
	}
	var reservationID *domain.CreditReservationID
	rows, err := tx.Query(ctx, `SELECT id, status, credit_reservation_id FROM call_attempts
		WHERE request_id=$1 AND status IN ('preparing','scheduled','dialing','ringing','in_call') FOR UPDATE`, string(id))
	if err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: lock active attempts: %w", err)
	}
	type active struct {
		id, status  string
		reservation sql.NullString
	}
	var actives []active
	for rows.Next() {
		var a active
		if err := rows.Scan(&a.id, &a.status, &a.reservation); err != nil {
			rows.Close()
			return domain.CallRequest{}, nil, err
		}
		actives = append(actives, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.CallRequest{}, nil, err
	}
	for _, a := range actives {
		if a.status != string(domain.AttemptPreparing) && a.status != string(domain.AttemptScheduled) {
			return domain.CallRequest{}, nil, ports.ErrNotEligible
		}
		if a.reservation.Valid {
			v := domain.CreditReservationID(a.reservation.String)
			reservationID = &v
		}
		if _, err := tx.Exec(ctx, `UPDATE call_attempts SET status='cancelled', updated_at=$2 WHERE id=$1`, a.id, now); err != nil {
			return domain.CallRequest{}, nil, fmt.Errorf("postgres: cancel attempt: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE call_requests SET status='cancelled', cancelled_at=$2,
		cancelled_by='owner', next_attempt_at=NULL, blocked_reason='', lease_owner='', lease_until=NULL,
		updated_at=$2 WHERE id=$1`, string(id), now); err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: cancel request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, nil, fmt.Errorf("postgres: cancel request commit: %w", err)
	}
	req.Status, req.CancelledAt, req.CancelledBy = domain.RequestCancelled, &now, "owner"
	req.NextAttemptAt, req.BlockedReason, req.LeaseOwner, req.LeaseUntil = nil, "", "", nil
	req.UpdatedAt = now
	_ = actor
	return req, reservationID, nil
}

func (s *Store) MarkCancelRequested(ctx context.Context, userID domain.UserID, id domain.CallRequestID, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: mark cancel requested begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	req, err := scanCallRequest(tx.QueryRow(ctx, `SELECT `+callRequestColumns+` FROM call_requests
		WHERE id=$1 AND user_id=$2 FOR UPDATE`, string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: request %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: lock request: %w", err)
	}
	if req.Status == domain.RequestCompleted {
		return domain.CallRequest{}, ports.ErrConflict
	}
	if req.Status != domain.RequestCalling {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	var crediting bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE request_id=$1 AND finalization_state='crediting')`, string(id)).Scan(&crediting); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: crediting attempt check: %w", err)
	}
	if crediting {
		return domain.CallRequest{}, ports.ErrConflict
	}
	if req.CancelRequestedAt == nil {
		if _, err := tx.Exec(ctx, `UPDATE call_requests SET cancel_requested_at=$2, updated_at=$2
			WHERE id=$1`, string(id), now); err != nil {
			return domain.CallRequest{}, fmt.Errorf("postgres: mark cancel requested: %w", err)
		}
		req.CancelRequestedAt = &now
		req.UpdatedAt = now
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: mark cancel requested commit: %w", err)
	}
	return req, nil
}

func (s *Store) ReadCallControl(ctx context.Context) (domain.CallControl, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallControl{}, err
	}
	var c domain.CallControl
	err := s.pool.QueryRow(ctx, `SELECT dialing_enabled, cancel_active, actor, reason, updated_at
		FROM call_control WHERE id='global'`).Scan(&c.DialingEnabled, &c.CancelActive, &c.Actor, &c.Reason, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallControl{DialingEnabled: false}, nil
	}
	if err != nil {
		return domain.CallControl{}, fmt.Errorf("postgres: read call control: %w", err)
	}
	return c, nil
}

func (s *Store) WriteCallControl(ctx context.Context, control domain.CallControl) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(control.Actor) == "" || strings.TrimSpace(control.Reason) == "" {
		return ports.ErrInvalidInput
	}
	if control.UpdatedAt.IsZero() {
		control.UpdatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO call_control (id, dialing_enabled, cancel_active, actor, reason, updated_at)
		VALUES ('global',$1,$2,$3,$4,$5)
		ON CONFLICT (id) DO UPDATE SET dialing_enabled=EXCLUDED.dialing_enabled,
		cancel_active=EXCLUDED.cancel_active, actor=EXCLUDED.actor, reason=EXCLUDED.reason,
		updated_at=EXCLUDED.updated_at`, control.DialingEnabled, control.CancelActive,
		control.Actor, control.Reason, control.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: write call control: %w", err)
	}
	return nil
}

func (s *Store) ListActiveAttempts(ctx context.Context) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE status IN ('preparing','scheduled','dialing','ringing','in_call') ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list active attempts: %w", err)
	}
	defer rows.Close()
	var out []domain.CallAttempt
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListPendingFinalizationAttempts(ctx context.Context) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE finalization_state <> 'finalized' ORDER BY updated_at, id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list pending attempts: %w", err)
	}
	defer rows.Close()
	var out []domain.CallAttempt
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListAttemptsByRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := s.GetCallRequest(ctx, userID, requestID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE request_id=$1 AND user_id=$2 ORDER BY attempt_number, id`, string(requestID), string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list attempts: %w", err)
	}
	defer rows.Close()
	var out []domain.CallAttempt
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListAttemptsForLimits(ctx context.Context, since time.Time) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+attemptColumns+` FROM call_attempts
		WHERE started_at IS NOT NULL AND started_at >= $1 ORDER BY started_at`, since)
	if err != nil {
		return nil, fmt.Errorf("postgres: list attempts for limits: %w", err)
	}
	defer rows.Close()
	var out []domain.CallAttempt
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

const appointmentColumns = `a.id, a.user_id, a.request_id, a.candidate_id, a.practice_id,
	a.doctor_id, a.doctor_name, a.starts_at, a.ends_at, a.timezone, a.confirmation_reference,
	a.source_call_id, a.status, a.created_at, a.updated_at, COALESCE(c.practice_snapshot->>'name','')`

func scanAppointment(row rowScanner) (domain.Appointment, error) {
	var (
		a                                   domain.Appointment
		id, userID, requestID, practiceID   string
		candidateID, doctorID, sourceCallID sql.NullString
		status, practiceName                string
	)
	if err := row.Scan(&id, &userID, &requestID, &candidateID, &practiceID, &doctorID,
		&a.DoctorName, &a.StartsAt, &a.EndsAt, &a.Timezone, &a.ConfirmationReference,
		&sourceCallID, &status, &a.CreatedAt, &a.UpdatedAt, &practiceName); err != nil {
		return domain.Appointment{}, err
	}
	a.ID = domain.AppointmentID(id)
	a.UserID = domain.UserID(userID)
	a.RequestID = domain.CallRequestID(requestID)
	a.PracticeID = domain.PracticeID(practiceID)
	a.PracticeName = practiceName
	a.Status = status
	if candidateID.Valid {
		v := candidateID.String
		a.CandidateID = &v
	}
	if doctorID.Valid {
		v := domain.DoctorID(doctorID.String)
		a.DoctorID = &v
	}
	if sourceCallID.Valid {
		v := domain.CallID(sourceCallID.String)
		a.SourceCallID = &v
	}
	return a, nil
}

const appointmentFrom = ` FROM appointments a LEFT JOIN call_request_candidates c ON c.id = a.candidate_id`

func (s *Store) ListAppointments(ctx context.Context, userID domain.UserID) ([]domain.Appointment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+appointmentColumns+appointmentFrom+`
		WHERE a.user_id=$1 ORDER BY a.created_at DESC, a.id DESC`, string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list appointments: %w", err)
	}
	defer rows.Close()
	var out []domain.Appointment
	for rows.Next() {
		a, err := scanAppointment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetAppointment(ctx context.Context, userID domain.UserID, id domain.AppointmentID) (domain.Appointment, error) {
	if err := ctx.Err(); err != nil {
		return domain.Appointment{}, err
	}
	a, err := scanAppointment(s.pool.QueryRow(ctx, `SELECT `+appointmentColumns+appointmentFrom+`
		WHERE a.id=$1 AND a.user_id=$2`, string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Appointment{}, fmt.Errorf("postgres: appointment %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.Appointment{}, fmt.Errorf("postgres: get appointment: %w", err)
	}
	return a, nil
}
