package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const transcriptColumns = `id, request_id, call_id, user_id, seq, speaker, original_text,
	original_language, target_language, translated_text, translated_language,
	translation_state, translation_attempts, translation_lease_owner, translation_lease_until,
	translated_at, occurred_at, created_at, retention_expires_at`

var _ ports.TranscriptStore = (*Store)(nil)

// TranscriptStore returns the Postgres transcript store view.
func (s *Store) TranscriptStore() ports.TranscriptStore { return s }

func scanTranscript(row rowScanner) (domain.TranscriptSegment, error) {
	var (
		seg              domain.TranscriptSegment
		id, reqID        string
		callID, userID   string
		seq              int64
		speaker          string
		originalText     string
		originalLanguage string
		targetLanguage   string
		translatedText   sql.NullString
		translatedLang   sql.NullString
		state            string
		attempts         int32
		leaseOwner       string
		leaseUntil       sql.NullTime
		translatedAt     sql.NullTime
		occurredAt       time.Time
		createdAt        time.Time
		retention        sql.NullTime
	)
	if err := row.Scan(&id, &reqID, &callID, &userID, &seq, &speaker, &originalText,
		&originalLanguage, &targetLanguage, &translatedText, &translatedLang, &state, &attempts,
		&leaseOwner, &leaseUntil, &translatedAt, &occurredAt, &createdAt, &retention); err != nil {
		return domain.TranscriptSegment{}, err
	}
	seg = domain.TranscriptSegment{
		ID:                    id,
		RequestID:             domain.CallRequestID(reqID),
		CallID:                domain.CallID(callID),
		UserID:                domain.UserID(userID),
		Seq:                   seq,
		Speaker:               domain.TranscriptSpeaker(speaker),
		OriginalText:          originalText,
		OriginalLanguage:      originalLanguage,
		TargetLanguage:        targetLanguage,
		TranslationState:      domain.TranslationState(state),
		TranslationAttempts:   int(attempts),
		TranslationLeaseOwner: leaseOwner,
		OccurredAt:            occurredAt.UTC(),
		CreatedAt:             createdAt.UTC(),
	}
	if translatedText.Valid {
		v := translatedText.String
		seg.TranslatedText = &v
	}
	if translatedLang.Valid {
		v := translatedLang.String
		seg.TranslatedLanguage = &v
	}
	if leaseUntil.Valid {
		v := leaseUntil.Time.UTC()
		seg.TranslationLeaseUntil = &v
	}
	if translatedAt.Valid {
		v := translatedAt.Time.UTC()
		seg.TranslatedAt = &v
	}
	if retention.Valid {
		v := retention.Time.UTC()
		seg.RetentionExpiresAt = &v
	}
	return seg, nil
}

func (s *Store) AppendTranscriptSegment(ctx context.Context, in ports.TranscriptAppend) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	if in.RequestID == "" || in.CallID == "" || in.UserID == "" ||
		strings.TrimSpace(in.OriginalText) == "" || strings.TrimSpace(in.OriginalLanguage) == "" ||
		strings.TrimSpace(in.TargetLanguage) == "" ||
		(in.Speaker != domain.SpeakerAssistant && in.Speaker != domain.SpeakerPractice) {
		return domain.TranscriptSegment{}, ports.ErrInvalidInput
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	occurred := in.OccurredAt.UTC()
	if occurred.IsZero() {
		occurred = now
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: append transcript begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var ownerID string
	if err := tx.QueryRow(ctx, `SELECT user_id FROM call_requests WHERE id = $1 FOR UPDATE`,
		string(in.RequestID)).Scan(&ownerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TranscriptSegment{}, ports.ErrNotFound
		}
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: lock transcript request: %w", err)
	}
	if ownerID != string(in.UserID) {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	var attemptExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM call_attempts
		WHERE id = $1 AND request_id = $2 AND user_id = $3)`,
		string(in.CallID), string(in.RequestID), string(in.UserID)).Scan(&attemptExists); err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: transcript attempt check: %w", err)
	}
	if !attemptExists {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	var last int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(seq), 0) FROM transcript_segments WHERE request_id = $1`,
		string(in.RequestID)).Scan(&last); err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: transcript sequence: %w", err)
	}
	seg := domain.TranscriptSegment{
		ID:                 domain.NewTranscriptSegmentID(),
		RequestID:          in.RequestID,
		CallID:             in.CallID,
		UserID:             in.UserID,
		Seq:                last + 1,
		Speaker:            in.Speaker,
		OriginalText:       in.OriginalText,
		OriginalLanguage:   in.OriginalLanguage,
		TargetLanguage:     in.TargetLanguage,
		TranslationState:   in.TranslationState,
		OccurredAt:         occurred,
		RetentionExpiresAt: in.RetentionExpiresAt,
		CreatedAt:          now,
	}
	if _, err := tx.Exec(ctx, `INSERT INTO transcript_segments (`+transcriptColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		seg.ID, string(seg.RequestID), string(seg.CallID), string(seg.UserID), seg.Seq,
		string(seg.Speaker), seg.OriginalText, seg.OriginalLanguage, seg.TargetLanguage,
		nil, nil, string(seg.TranslationState), 0, "", nil, nil, seg.OccurredAt, seg.CreatedAt,
		seg.RetentionExpiresAt); err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: insert transcript segment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: append transcript commit: %w", err)
	}
	return seg, nil
}

func (s *Store) ListTranscriptSegments(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+transcriptColumns+` FROM transcript_segments
		WHERE user_id = $1 AND request_id = $2
		  AND (retention_expires_at IS NULL OR retention_expires_at > $3)
		ORDER BY seq, id`, string(userID), string(requestID), now)
	if err != nil {
		return nil, fmt.Errorf("postgres: list transcript segments: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TranscriptSegment, 0)
	for rows.Next() {
		seg, err := scanTranscript(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan transcript segment: %w", err)
		}
		out = append(out, seg)
	}
	return out, rows.Err()
}

func (s *Store) GetTranscriptCallContext(ctx context.Context, callID domain.CallID) (ports.TranscriptCallContext, error) {
	attempt, err := s.GetAttempt(ctx, callID)
	if err != nil {
		return ports.TranscriptCallContext{}, err
	}
	req, err := s.GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
	if err != nil {
		return ports.TranscriptCallContext{}, err
	}
	return ports.TranscriptCallContext{Attempt: attempt, Request: req}, nil
}

func (s *Store) GetTranscriptRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (domain.CallRequest, error) {
	return s.GetCallRequest(ctx, userID, requestID)
}

func (s *Store) ListTranscriptCalls(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]ports.TranscriptCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, candidate_id, status, started_at, finished_at, transcript_incomplete
		FROM call_attempts WHERE user_id = $1 AND request_id = $2 ORDER BY attempt_number, id`,
		string(userID), string(requestID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list transcript calls: %w", err)
	}
	defer rows.Close()
	out := make([]ports.TranscriptCall, 0)
	for rows.Next() {
		var (
			id, candidateID, status string
			startedAt, finishedAt   sql.NullTime
			incomplete              bool
		)
		if err := rows.Scan(&id, &candidateID, &status, &startedAt, &finishedAt, &incomplete); err != nil {
			return nil, fmt.Errorf("postgres: scan transcript call: %w", err)
		}
		c := ports.TranscriptCall{
			CallID: domain.CallID(id), CandidateID: candidateID,
			Status: domain.CallAttemptStatus(status), TranscriptIncomplete: incomplete,
		}
		if startedAt.Valid {
			v := startedAt.Time.UTC()
			c.StartedAt = &v
		}
		if finishedAt.Valid {
			v := finishedAt.Time.UTC()
			c.FinishedAt = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ClaimPendingTranslations(ctx context.Context, now, leaseUntil time.Time, owner string, limit int) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(owner) == "" {
		return nil, ports.ErrInvalidInput
	}
	if limit <= 0 {
		limit = 16
	}
	rows, err := s.pool.Query(ctx, `UPDATE transcript_segments
		SET translation_attempts = translation_attempts + 1,
		    translation_lease_owner = $3,
		    translation_lease_until = $2
		WHERE id IN (
			SELECT id FROM transcript_segments
			WHERE translation_state = 'pending'
			  AND (translation_lease_until IS NULL OR translation_lease_until <= $1)
			ORDER BY seq, id
			LIMIT $4
			FOR UPDATE SKIP LOCKED
		)
		RETURNING `+transcriptColumns, now, leaseUntil, owner, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: claim translations: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TranscriptSegment, 0)
	for rows.Next() {
		seg, err := scanTranscript(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan claimed translation: %w", err)
		}
		out = append(out, seg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seq == out[j].Seq {
			return out[i].ID < out[j].ID
		}
		return out[i].Seq < out[j].Seq
	})
	return out, nil
}

func (s *Store) CompleteTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	translatedText, translatedLanguage string, now time.Time) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	seg, err := scanTranscript(s.pool.QueryRow(ctx, `UPDATE transcript_segments
		SET translation_state = 'ready', translated_text = $4, translated_language = $5,
		    translated_at = $6, translation_lease_owner = '', translation_lease_until = NULL
		WHERE id = $1 AND user_id = $2 AND translation_lease_owner = $3
		  AND translation_state = 'pending'
		RETURNING `+transcriptColumns,
		segmentID, string(userID), leaseOwner, translatedText, translatedLanguage, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TranscriptSegment{}, s.transcriptConflict(ctx, segmentID, userID)
	}
	if err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: complete translation: %w", err)
	}
	return seg, nil
}

func (s *Store) FailTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	now time.Time, maxAttempts int, backoff time.Duration) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	var retryUntil *time.Time
	if backoff > 0 {
		v := now.UTC().Add(backoff)
		retryUntil = &v
	}
	seg, err := scanTranscript(s.pool.QueryRow(ctx, `UPDATE transcript_segments
		SET translation_state = CASE WHEN translation_attempts >= $4 THEN 'failed' ELSE 'pending' END,
		    translation_lease_owner = '',
		    translation_lease_until = CASE WHEN translation_attempts >= $4 THEN NULL ELSE $5::timestamptz END,
		    translated_text = CASE WHEN translation_attempts >= $4 THEN NULL ELSE translated_text END,
		    translated_language = CASE WHEN translation_attempts >= $4 THEN NULL ELSE translated_language END
		WHERE id = $1 AND user_id = $2 AND translation_lease_owner = $3
		  AND translation_state = 'pending'
		RETURNING `+transcriptColumns,
		segmentID, string(userID), leaseOwner, maxAttempts, retryUntil))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TranscriptSegment{}, s.transcriptConflict(ctx, segmentID, userID)
	}
	if err != nil {
		return domain.TranscriptSegment{}, fmt.Errorf("postgres: fail translation: %w", err)
	}
	return seg, nil
}

func (s *Store) transcriptConflict(ctx context.Context, segmentID string, userID domain.UserID) error {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transcript_segments
		WHERE id = $1 AND user_id = $2)`, segmentID, string(userID)).Scan(&exists); err != nil {
		return fmt.Errorf("postgres: transcript existence check: %w", err)
	}
	if !exists {
		return ports.ErrNotFound
	}
	return ports.ErrConflict
}

func (s *Store) MarkTranscriptIncomplete(ctx context.Context, callID domain.CallID, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE call_attempts SET transcript_incomplete = true WHERE id = $1`,
		string(callID))
	if err != nil {
		return fmt.Errorf("postgres: mark transcript incomplete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotFound
	}
	return nil
}
