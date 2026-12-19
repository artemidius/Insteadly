package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.CallCardStore on Postgres.
var _ ports.CallCardStore = (*Store)(nil)

const callCardColumns = `user_id, card`

const callRequestColumns = `id, card_id, user_id, market_id, locale, target_mode, target_practice_id,
	target_specialty_code, target_max_credit_spend, call_language, excluded_practice_ids,
	authorization_attested, authorized_at, status, outcome, next_attempt_at, attempt_count,
	blocked_reason, completed_at, cancel_requested_at, cancelled_at, cancelled_by,
	lease_owner, lease_until, confirmed_at, created_at, updated_at`

// CreateCallCard inserts a draft card owned by the card's UserID.
func (s *Store) CreateCallCard(ctx context.Context, card domain.CallCard) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	if card.UserID == "" || card.ID == "" || card.Status != domain.CallCardDraft || card.Revision < 1 {
		return domain.CallCard{}, fmt.Errorf("postgres: callcard: owner, id, draft status and revision are required")
	}
	payload, err := json.Marshal(card)
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: encode callcard: %w", err)
	}
	practiceID, specialty := callTargetPointers(card.Target)
	tag, err := s.pool.Exec(ctx, `INSERT INTO call_cards
		(id, user_id, market_id, locale, status, revision, target_mode, target_practice_id,
		 target_specialty_code, target_max_credit_spend, card, confirmed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (id) DO NOTHING`,
		string(card.ID), string(card.UserID), card.MarketID, card.Locale, string(card.Status), card.Revision,
		string(card.Target.Mode), practiceID, specialty, card.Target.MaxCreditSpend, payload,
		card.ConfirmedAt, card.CreatedAt.UTC(), card.UpdatedAt.UTC())
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: create callcard: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.CallCard{}, fmt.Errorf("postgres: callcard %s: %w", card.ID, ports.ErrConflict)
	}
	return card, nil
}

// GetCallCard returns one owner card; cross-user IDs are ErrNotFound.
func (s *Store) GetCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	card, err := scanCallCard(s.pool.QueryRow(ctx,
		`SELECT `+callCardColumns+` FROM call_cards WHERE id = $1 AND user_id = $2`,
		string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallCard{}, fmt.Errorf("postgres: callcard %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: get callcard: %w", err)
	}
	card.UserID = userID
	return card, nil
}

// ListCallCards returns the owner's cards newest first.
func (s *Store) ListCallCards(ctx context.Context, userID domain.UserID) ([]domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+callCardColumns+` FROM call_cards WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list callcards: %w", err)
	}
	defer rows.Close()
	cards := make([]domain.CallCard, 0)
	for rows.Next() {
		card, err := scanCallCard(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan callcard: %w", err)
		}
		card.UserID = userID
		cards = append(cards, card)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: callcard rows: %w", err)
	}
	return cards, nil
}

// UpdateCallCard locks the card, enforces owner/draft/revision, applies the change and
// writes the new revision.
func (s *Store) UpdateCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, apply func(*domain.CallCard) error) (domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallCard{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: update callcard begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var storedUser string
	var payload []byte
	var status string
	var revision int32
	err = tx.QueryRow(ctx, `SELECT user_id, card, status, revision FROM call_cards
		WHERE id = $1 AND user_id = $2 FOR UPDATE`, string(id), string(userID)).
		Scan(&storedUser, &payload, &status, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallCard{}, fmt.Errorf("postgres: callcard %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: lock callcard: %w", err)
	}
	card := domain.CallCard{}
	if err := json.Unmarshal(payload, &card); err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: decode callcard: %w", err)
	}
	card.UserID = domain.UserID(storedUser)
	if status != string(domain.CallCardDraft) || card.Status != domain.CallCardDraft {
		return domain.CallCard{}, ports.ErrCardConfirmed
	}
	if int(revision) != expectedRevision || card.Revision != expectedRevision {
		return domain.CallCard{}, ports.ErrCardChanged
	}
	if err := apply(&card); err != nil {
		return domain.CallCard{}, err
	}
	if card.ID != id || card.UserID != userID || card.Status != domain.CallCardDraft ||
		card.Revision != expectedRevision+1 {
		return domain.CallCard{}, ports.ErrCardChanged
	}
	updated, err := json.Marshal(card)
	if err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: encode callcard: %w", err)
	}
	practiceID, specialty := callTargetPointers(card.Target)
	if _, err := tx.Exec(ctx, `UPDATE call_cards SET
		market_id = $1, locale = $2, status = $3, revision = $4, target_mode = $5,
		target_practice_id = $6, target_specialty_code = $7, target_max_credit_spend = $8,
		card = $9, confirmed_at = $10, updated_at = $11
		WHERE id = $12 AND user_id = $13`,
		card.MarketID, card.Locale, string(card.Status), card.Revision, string(card.Target.Mode),
		practiceID, specialty, card.Target.MaxCreditSpend, updated, card.ConfirmedAt,
		card.UpdatedAt.UTC(), string(id), string(userID)); err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: update callcard: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallCard{}, fmt.Errorf("postgres: update callcard commit: %w", err)
	}
	return card, nil
}

// ConfirmCallCard atomically confirms the card and writes the request, the specific
// candidate snapshot and the authorization + document consent rows. A confirmed card
// returns its existing request without writes.
func (s *Store) ConfirmCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, docs []domain.LegalAcceptance, authorizedAt, now time.Time, makeRequest func(domain.CallCard) (domain.CallRequest, error)) (domain.CallRequest, domain.CallCard, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: confirm begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var storedUser, status string
	var payload []byte
	var revision int32
	err = tx.QueryRow(ctx, `SELECT user_id, card, status, revision FROM call_cards
		WHERE id = $1 AND user_id = $2 FOR UPDATE`, string(id), string(userID)).
		Scan(&storedUser, &payload, &status, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: callcard %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: lock callcard: %w", err)
	}
	card := domain.CallCard{}
	if err := json.Unmarshal(payload, &card); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: decode callcard: %w", err)
	}
	card.UserID = domain.UserID(storedUser)
	if int(revision) != expectedRevision || card.Revision != expectedRevision {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
	}
	if status == string(domain.CallCardConfirmed) || card.Status == domain.CallCardConfirmed {
		// The caller does not know the request ID; look it up by the unique card id.
		req, err := s.getCallRequestByCardTx(ctx, tx, userID, id)
		if err != nil {
			return domain.CallRequest{}, domain.CallCard{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: confirm commit: %w", err)
		}
		return req, card, nil
	}
	request, err := makeRequest(card)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	if request.UserID != userID || request.CardID != id || request.MarketID != card.MarketID || request.ID == "" {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: invalid call request")
	}
	request.UserID = userID
	targetPracticeID, specialty := callTargetPointers(request.Target)
	if _, err := tx.Exec(ctx, `INSERT INTO call_requests
		(id, card_id, user_id, market_id, locale, target_mode, target_practice_id, target_specialty_code,
		 target_max_credit_spend, call_language, excluded_practice_ids, authorization_attested,
		 authorized_at, status, confirmed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true,$12,$13,$14,$15,$16)`,
		string(request.ID), string(request.CardID), string(userID), request.MarketID, card.Locale,
		string(request.Target.Mode), targetPracticeID, specialty, request.Target.MaxCreditSpend,
		request.CallLanguage, practiceIDStrings(request.ExcludedPracticeIDs), authorizedAt.UTC(),
		request.Status, request.ConfirmedAt.UTC(), request.CreatedAt.UTC(), request.UpdatedAt.UTC()); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: insert call request: %w", err)
	}
	if request.Target.Mode == domain.TargetSpecificPractice {
		if request.Target.PracticeID == nil {
			return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
		}
		candidate, ok := providedCandidate(request, *request.Target.PracticeID, request.MarketID, now)
		if !ok {
			snapshot, err := s.practiceSnapshotTx(ctx, tx, *request.Target.PracticeID)
			if err != nil {
				if errors.Is(err, ports.ErrNotFound) {
					return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
				}
				return domain.CallRequest{}, domain.CallCard{}, err
			}
			candidate = domain.CallRequestCandidate{
				ID:               domain.NewCallRequestCandidateID(),
				RequestID:        request.ID,
				PracticeID:       snapshot.ID,
				PracticeSnapshot: snapshot,
				Status:           "selected",
				Position:         1,
				CreatedAt:        now.UTC(),
			}
		}
		snapshotJSON, err := json.Marshal(candidate.PracticeSnapshot)
		if err != nil {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: encode practice snapshot: %w", err)
		}
		candidate.RequestID = request.ID
		if candidate.Position == 0 {
			candidate.Position = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_request_candidates
			(id, request_id, practice_id, practice_snapshot, status, position, attempt_count, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			candidate.ID, string(request.ID), string(candidate.PracticeID), snapshotJSON, candidate.Status, candidate.Position, candidate.AttemptCount, candidate.CreatedAt.UTC()); err != nil {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: insert candidate: %w", err)
		}
		request.Candidates = []domain.CallRequestCandidate{candidate}
	} else {
		request.Candidates = nil
	}
	authRow := domain.LegalAcceptance{
		DocumentID:    domain.AuthorizationConsentDocumentID,
		Version:       "attested",
		EffectiveDate: authorizedAt.UTC().Format("2006-01-02"),
		Locale:        card.Locale,
		AcceptedAt:    authorizedAt.UTC(),
	}
	allDocs := append([]domain.LegalAcceptance{authRow}, docs...)
	for _, doc := range allDocs {
		effective, err := time.Parse("2006-01-02", doc.EffectiveDate)
		if err != nil {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: consent effective date")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_request_consents
			(request_id, document_id, document_version, effective_date, locale, accepted_at)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			string(request.ID), doc.DocumentID, doc.Version, effective, doc.Locale, doc.AcceptedAt.UTC()); err != nil {
			return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: insert consent: %w", err)
		}
	}
	request.Consents = allDocs
	card.Status = domain.CallCardConfirmed
	card.AuthorizationAttested = true
	card.ConsentSnapshot = append([]domain.LegalAcceptance(nil), docs...)
	card.ConfirmedAt = &now
	card.UpdatedAt = now
	updatedCard, err := json.Marshal(card)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: encode callcard: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE call_cards SET status = 'confirmed', card = $1,
		confirmed_at = $2, updated_at = $3 WHERE id = $4 AND user_id = $5`,
		updatedCard, now.UTC(), now.UTC(), string(id), string(userID)); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: confirm card: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CallRequest{}, domain.CallCard{}, fmt.Errorf("postgres: confirm commit: %w", err)
	}
	return request, card, nil
}

// GetCallRequest returns one owner request with candidates and consent rows.
func (s *Store) GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	req, err := scanCallRequest(s.pool.QueryRow(ctx,
		`SELECT `+callRequestColumns+` FROM call_requests WHERE id = $1 AND user_id = $2`,
		string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, fmt.Errorf("postgres: call request %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: get call request: %w", err)
	}
	if err := s.loadRequestExtras(ctx, &req); err != nil {
		return domain.CallRequest{}, err
	}
	return req, nil
}

// ListCallRequests returns the owner's requests newest first.
func (s *Store) ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+callRequestColumns+` FROM call_requests WHERE user_id = $1
		 ORDER BY confirmed_at DESC, id DESC`, string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list call requests: %w", err)
	}
	defer rows.Close()
	out := make([]domain.CallRequest, 0)
	for rows.Next() {
		req, err := scanCallRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan call request: %w", err)
		}
		if err := s.loadRequestExtras(ctx, &req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: call request rows: %w", err)
	}
	return out, nil
}

func scanCallCard(row rowScanner) (domain.CallCard, error) {
	var userID string
	var payload []byte
	if err := row.Scan(&userID, &payload); err != nil {
		return domain.CallCard{}, err
	}
	var card domain.CallCard
	if err := json.Unmarshal(payload, &card); err != nil {
		return domain.CallCard{}, fmt.Errorf("decode callcard: %w", err)
	}
	card.UserID = domain.UserID(userID)
	return card, nil
}

func scanCallRequest(row rowScanner) (domain.CallRequest, error) {
	var req domain.CallRequest
	var id, cardID, userID, marketID, locale, mode, status, language string
	var practiceID, specialty *string
	var maxSpend, attemptCount int32
	var excluded []string
	var authorized bool
	var authorizedAt, confirmedAt, createdAt, updatedAt time.Time
	var outcome []byte
	var nextAttempt, completedAt, cancelRequestedAt, cancelledAt, leaseUntil *time.Time
	var blockedReason, cancelledBy, leaseOwner string
	if err := row.Scan(&id, &cardID, &userID, &marketID, &locale, &mode, &practiceID, &specialty,
		&maxSpend, &language, &excluded, &authorized, &authorizedAt, &status, &outcome,
		&nextAttempt, &attemptCount, &blockedReason, &completedAt, &cancelRequestedAt,
		&cancelledAt, &cancelledBy, &leaseOwner, &leaseUntil, &confirmedAt, &createdAt, &updatedAt); err != nil {
		return domain.CallRequest{}, err
	}
	req = domain.CallRequest{
		ID:       domain.CallRequestID(id),
		UserID:   domain.UserID(userID),
		CardID:   domain.CallCardID(cardID),
		MarketID: marketID,
		Locale:   locale,
		Target: domain.CallCardTarget{
			Mode:           domain.TargetMode(mode),
			PracticeID:     practiceIDValue(practiceID),
			SpecialtyCode:  specialty,
			MaxCreditSpend: int(maxSpend),
		},
		CallLanguage:        language,
		ExcludedPracticeIDs: practiceIDs(excluded),
		Status:              status,
		NextAttemptAt:       nextAttempt,
		Attempts:            int(attemptCount),
		BlockedReason:       blockedReason,
		ConfirmedAt:         confirmedAt,
		CompletedAt:         completedAt,
		CancelRequestedAt:   cancelRequestedAt,
		CancelledAt:         cancelledAt,
		CancelledBy:         cancelledBy,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
		LeaseOwner:          leaseOwner,
		LeaseUntil:          leaseUntil,
	}
	if len(outcome) > 0 {
		var out domain.Outcome
		if err := json.Unmarshal(outcome, &out); err != nil {
			return domain.CallRequest{}, fmt.Errorf("decode call request outcome: %w", err)
		}
		req.Outcome = &out
	}
	_ = authorized
	_ = authorizedAt
	return req, nil
}

func (s *Store) loadRequestExtras(ctx context.Context, req *domain.CallRequest) error {
	rows, err := s.pool.Query(ctx, `SELECT id, practice_id, practice_snapshot, status, position, attempt_count, created_at
		FROM call_request_candidates WHERE request_id = $1 ORDER BY position, id`, string(req.ID))
	if err != nil {
		return fmt.Errorf("postgres: load candidates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c domain.CallRequestCandidate
		var id, practiceID, status string
		var snapshot []byte
		var position, attemptCount int32
		var createdAt time.Time
		if err := rows.Scan(&id, &practiceID, &snapshot, &status, &position, &attemptCount, &createdAt); err != nil {
			return fmt.Errorf("postgres: scan candidate: %w", err)
		}
		if err := json.Unmarshal(snapshot, &c.PracticeSnapshot); err != nil {
			return fmt.Errorf("postgres: decode candidate snapshot: %w", err)
		}
		c.ID = id
		c.RequestID = req.ID
		c.PracticeID = domain.PracticeID(practiceID)
		c.Status = status
		c.Position = int(position)
		c.AttemptCount = int(attemptCount)
		c.CreatedAt = createdAt
		req.Candidates = append(req.Candidates, c)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("postgres: candidate rows: %w", err)
	}
	rows.Close()
	consentRows, err := s.pool.Query(ctx, `SELECT document_id, document_version, effective_date, locale, accepted_at
		FROM call_request_consents WHERE request_id = $1 ORDER BY accepted_at, document_id`, string(req.ID))
	if err != nil {
		return fmt.Errorf("postgres: load consents: %w", err)
	}
	defer consentRows.Close()
	for consentRows.Next() {
		var doc domain.LegalAcceptance
		var effective time.Time
		if err := consentRows.Scan(&doc.DocumentID, &doc.Version, &effective, &doc.Locale, &doc.AcceptedAt); err != nil {
			return fmt.Errorf("postgres: scan consent: %w", err)
		}
		doc.EffectiveDate = effective.UTC().Format("2006-01-02")
		req.Consents = append(req.Consents, doc)
	}
	if err := consentRows.Err(); err != nil {
		return fmt.Errorf("postgres: consent rows: %w", err)
	}
	return nil
}

func (s *Store) getCallRequestByCardTx(ctx context.Context, tx pgx.Tx, userID domain.UserID, cardID domain.CallCardID) (domain.CallRequest, error) {
	req, err := scanCallRequest(tx.QueryRow(ctx,
		`SELECT `+callRequestColumns+` FROM call_requests WHERE card_id = $1 AND user_id = $2`,
		string(cardID), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CallRequest{}, ports.ErrCardChanged
	}
	if err != nil {
		return domain.CallRequest{}, fmt.Errorf("postgres: request by card: %w", err)
	}
	if err := s.loadRequestExtrasTx(ctx, tx, &req); err != nil {
		return domain.CallRequest{}, err
	}
	return req, nil
}

func (s *Store) loadRequestExtrasTx(ctx context.Context, tx pgx.Tx, req *domain.CallRequest) error {
	rows, err := tx.Query(ctx, `SELECT id, practice_id, practice_snapshot, status, position, attempt_count, created_at
		FROM call_request_candidates WHERE request_id = $1 ORDER BY position, id`, string(req.ID))
	if err != nil {
		return fmt.Errorf("postgres: load candidates: %w", err)
	}
	for rows.Next() {
		var c domain.CallRequestCandidate
		var id, practiceID, status string
		var snapshot []byte
		var position, attemptCount int32
		var createdAt time.Time
		if err := rows.Scan(&id, &practiceID, &snapshot, &status, &position, &attemptCount, &createdAt); err != nil {
			rows.Close()
			return fmt.Errorf("postgres: scan candidate: %w", err)
		}
		if err := json.Unmarshal(snapshot, &c.PracticeSnapshot); err != nil {
			rows.Close()
			return fmt.Errorf("postgres: decode candidate snapshot: %w", err)
		}
		c.ID = id
		c.RequestID = req.ID
		c.PracticeID = domain.PracticeID(practiceID)
		c.Status = status
		c.Position = int(position)
		c.AttemptCount = int(attemptCount)
		c.CreatedAt = createdAt
		req.Candidates = append(req.Candidates, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("postgres: candidate rows: %w", err)
	}
	consentRows, err := tx.Query(ctx, `SELECT document_id, document_version, effective_date, locale, accepted_at
		FROM call_request_consents WHERE request_id = $1 ORDER BY accepted_at, document_id`, string(req.ID))
	if err != nil {
		return fmt.Errorf("postgres: load consents: %w", err)
	}
	defer consentRows.Close()
	for consentRows.Next() {
		var doc domain.LegalAcceptance
		var effective time.Time
		if err := consentRows.Scan(&doc.DocumentID, &doc.Version, &effective, &doc.Locale, &doc.AcceptedAt); err != nil {
			return fmt.Errorf("postgres: scan consent: %w", err)
		}
		doc.EffectiveDate = effective.UTC().Format("2006-01-02")
		req.Consents = append(req.Consents, doc)
	}
	return consentRows.Err()
}

func (s *Store) practiceSnapshotTx(ctx context.Context, tx pgx.Tx, id domain.PracticeID) (domain.Practice, error) {
	p, err := scanPractice(tx.QueryRow(ctx,
		`SELECT `+prefixed("p", practiceColumns)+` FROM directory_practices p WHERE p.id = $1`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Practice{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.Practice{}, fmt.Errorf("postgres: practice snapshot: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT `+doctorColumns+` FROM directory_doctors WHERE practice_id = $1 ORDER BY display_name, id`, string(id))
	if err != nil {
		return domain.Practice{}, fmt.Errorf("postgres: snapshot doctors: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d domain.Doctor
		var did, practiceID, status string
		var lastVerified time.Time
		var isSynthetic bool
		if err := rows.Scan(&did, &practiceID, &d.DisplayName, &d.SpecialtyCodes, &d.Languages,
			&d.Provenance.SourceName, &d.Provenance.SourceURL, &d.Provenance.SourceLicense,
			&d.Provenance.SourceRecordID, &lastVerified, &status, &isSynthetic); err != nil {
			return domain.Practice{}, fmt.Errorf("postgres: scan snapshot doctor: %w", err)
		}
		d.ID = domain.DoctorID(did)
		d.PracticeID = domain.PracticeID(practiceID)
		d.Provenance.LastVerifiedAt = lastVerified
		d.VerificationStatus = domain.VerificationStatus(status)
		d.IsSynthetic = isSynthetic
		p.Doctors = append(p.Doctors, d)
	}
	if err := rows.Err(); err != nil {
		return domain.Practice{}, fmt.Errorf("postgres: snapshot doctor rows: %w", err)
	}
	return p, nil
}

func callTargetPointers(target domain.CallCardTarget) (*string, *string) {
	var practiceID *string
	if target.PracticeID != nil && *target.PracticeID != "" {
		v := string(*target.PracticeID)
		practiceID = &v
	}
	return practiceID, target.SpecialtyCode
}

func practiceIDStrings(ids []domain.PracticeID) []string {
	if len(ids) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}

func practiceIDs(values []string) []domain.PracticeID {
	if len(values) == 0 {
		return nil
	}
	out := make([]domain.PracticeID, 0, len(values))
	for _, v := range values {
		out = append(out, domain.PracticeID(v))
	}
	return out
}

func practiceIDValue(value *string) *domain.PracticeID {
	if value == nil || *value == "" {
		return nil
	}
	id := domain.PracticeID(*value)
	return &id
}

// providedCandidate accepts a snapshot the call-card service resolved with its own
// directory visibility. It rejects a mismatched or incomplete candidate so the store's
// fallback lookup (or an error) remains the fail-closed path.
func providedCandidate(request domain.CallRequest, practiceID domain.PracticeID, marketID string, now time.Time) (domain.CallRequestCandidate, bool) {
	if len(request.Candidates) != 1 {
		return domain.CallRequestCandidate{}, false
	}
	candidate := request.Candidates[0]
	if candidate.ID == "" || candidate.PracticeID != practiceID ||
		candidate.PracticeSnapshot.ID != practiceID || candidate.PracticeSnapshot.MarketID != marketID {
		return domain.CallRequestCandidate{}, false
	}
	if candidate.Status == "" {
		candidate.Status = "selected"
	}
	if candidate.CreatedAt.IsZero() {
		candidate.CreatedAt = now.UTC()
	}
	if candidate.Position == 0 {
		candidate.Position = 1
	}
	return candidate, true
}
