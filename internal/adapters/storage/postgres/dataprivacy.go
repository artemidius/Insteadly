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

// DataPrivacyStore returns the postgres 5B store (the Store itself).
func (s *Store) DataPrivacyStore() ports.DataPrivacyStore { return s }

var _ ports.DataPrivacyStore = (*Store)(nil)

const holdActiveSQL = `h.released_at IS NULL AND (h.expires_at IS NULL OR h.expires_at > $%[1]d) AND h.data_class IN ($%[2]d, '*') AND (h.user_id = %[3]s OR h.user_id = '*')`

// --- holds ---

func (s *Store) CreateRetentionHold(ctx context.Context, hold domain.RetentionHold) error {
	if hold.ID == "" {
		hold.ID = domain.NewRetentionHoldID()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO retention_holds
			(id, user_id, data_class, reason_code, ticket_ref, actor, placed_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		hold.ID, hold.UserID, hold.DataClass, hold.ReasonCode, hold.TicketRef, hold.Actor, hold.PlacedAt.UTC(), hold.ExpiresAt)
	return err
}

func (s *Store) ListRetentionHolds(ctx context.Context, includeReleased bool) ([]domain.RetentionHold, error) {
	query := `SELECT id, user_id, data_class, reason_code, ticket_ref, actor, placed_at, expires_at,
		released_at, released_by FROM retention_holds`
	if !includeReleased {
		query += ` WHERE released_at IS NULL`
	}
	query += ` ORDER BY placed_at DESC, id DESC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.RetentionHold, 0)
	for rows.Next() {
		var hold domain.RetentionHold
		if err := rows.Scan(&hold.ID, &hold.UserID, &hold.DataClass, &hold.ReasonCode, &hold.TicketRef,
			&hold.Actor, &hold.PlacedAt, &hold.ExpiresAt, &hold.ReleasedAt, &hold.ReleasedBy); err != nil {
			return nil, err
		}
		out = append(out, hold)
	}
	return out, rows.Err()
}

func (s *Store) ReleaseRetentionHold(ctx context.Context, id, releasedBy string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE retention_holds SET released_at=$2, released_by=$3
		WHERE id=$1 AND released_at IS NULL`, id, at.UTC(), releasedBy)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM retention_holds WHERE id=$1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ports.ErrNotFound
		}
	}
	return nil
}

func (s *Store) ListActiveRetentionHoldsForUser(ctx context.Context, userID domain.UserID, now time.Time) ([]domain.RetentionHold, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, data_class, reason_code, ticket_ref, actor, placed_at, expires_at,
		       released_at, released_by
		FROM retention_holds
		WHERE released_at IS NULL AND (expires_at IS NULL OR expires_at > $2)
		  AND (user_id = $1 OR user_id = '*')
		ORDER BY id`, string(userID), now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.RetentionHold, 0)
	for rows.Next() {
		var hold domain.RetentionHold
		if err := rows.Scan(&hold.ID, &hold.UserID, &hold.DataClass, &hold.ReasonCode, &hold.TicketRef,
			&hold.Actor, &hold.PlacedAt, &hold.ExpiresAt, &hold.ReleasedAt, &hold.ReleasedBy); err != nil {
			return nil, err
		}
		out = append(out, hold)
	}
	return out, rows.Err()
}

// --- deletion state ---

const deletionRequestColumns = `user_id, requested_at, identity_deleted_at, data_state, data_attempts,
	last_error_class, policy_version, data_completed_at`

func scanDeletionRequest(row pgx.Row) (domain.AccountDeletionRequest, error) {
	var req domain.AccountDeletionRequest
	var userID string
	err := row.Scan(&userID, &req.RequestedAt, &req.IdentityDeletedAt, &req.DataState,
		&req.DataAttempts, &req.LastErrorClass, &req.PolicyVersion, &req.DataCompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccountDeletionRequest{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.AccountDeletionRequest{}, err
	}
	req.UserID = domain.UserID(userID)
	return req, nil
}

func (s *Store) GetAccountDeletionRequest(ctx context.Context, userID domain.UserID) (domain.AccountDeletionRequest, bool, error) {
	req, err := scanDeletionRequest(s.pool.QueryRow(ctx,
		`SELECT `+deletionRequestColumns+` FROM account_deletion_requests WHERE user_id=$1`, string(userID)))
	if errors.Is(err, ports.ErrNotFound) {
		return domain.AccountDeletionRequest{}, false, nil
	}
	if err != nil {
		return domain.AccountDeletionRequest{}, false, err
	}
	return req, true, nil
}

func (s *Store) listDeletionRequests(ctx context.Context, where string, args ...any) ([]domain.AccountDeletionRequest, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+deletionRequestColumns+` FROM account_deletion_requests `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AccountDeletionRequest, 0)
	for rows.Next() {
		req, err := scanDeletionRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (s *Store) ListDeletionRequestsAwaitingData(ctx context.Context, now time.Time, limit int) ([]domain.AccountDeletionRequest, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.listDeletionRequests(ctx, `
		WHERE identity_deleted_at IS NOT NULL
		  AND (data_state IN ('pending','blocked')
		       OR (data_state = 'running' AND (data_lease_until IS NULL OR data_lease_until < $1)))
		ORDER BY requested_at, user_id LIMIT $2`, now.UTC(), limit)
}

func (s *Store) ClaimDeletionRequest(ctx context.Context, userID domain.UserID, owner string, now, leaseUntil time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE account_deletion_requests
		SET data_state='running', data_attempts=data_attempts+1, data_lease_owner=$2,
		    data_lease_until=$3, updated_at=$4
		WHERE user_id=$1 AND identity_deleted_at IS NOT NULL
		  AND (data_state IN ('pending','blocked')
		       OR (data_state='running' AND (data_lease_until IS NULL OR data_lease_until < $4)))`,
		string(userID), owner, leaseUntil.UTC(), now.UTC())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) UpdateDeletionState(ctx context.Context, userID domain.UserID, state, errorClass, policyVersion string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE account_deletion_requests
		SET data_state=$2, last_error_class=$3, policy_version=$4, data_lease_owner='',
		    data_lease_until=NULL, updated_at=$5
		WHERE user_id=$1`, string(userID), state, errorClass, policyVersion, at.UTC())
	return err
}

func (s *Store) CompleteDeletionData(ctx context.Context, userID domain.UserID, policyVersion string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE account_deletion_requests
		SET data_state='completed', last_error_class='', policy_version=$2, data_completed_at=$3,
		    data_lease_owner='', data_lease_until=NULL, updated_at=$3
		WHERE user_id=$1`, string(userID), policyVersion, at.UTC())
	return err
}

func (s *Store) SaveDeletionStep(ctx context.Context, step domain.AccountDeletionStep) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO account_deletion_steps
			(user_id, data_class, state, rows_deleted, rows_retained, error_class, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (user_id, data_class) DO UPDATE SET
			state=EXCLUDED.state,
			rows_deleted=GREATEST(account_deletion_steps.rows_deleted, EXCLUDED.rows_deleted),
			rows_retained=GREATEST(account_deletion_steps.rows_retained, EXCLUDED.rows_retained),
			error_class=EXCLUDED.error_class,
			updated_at=EXCLUDED.updated_at`,
		string(step.UserID), step.DataClass, step.State, step.RowsDeleted, step.RowsRetained,
		step.ErrorClass, step.UpdatedAt.UTC())
	return err
}

func (s *Store) ListDeletionSteps(ctx context.Context, userID domain.UserID) ([]domain.AccountDeletionStep, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT data_class, state, rows_deleted, rows_retained, error_class, updated_at
		FROM account_deletion_steps WHERE user_id=$1 ORDER BY data_class`, string(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AccountDeletionStep, 0)
	for rows.Next() {
		step := domain.AccountDeletionStep{UserID: userID}
		if err := rows.Scan(&step.DataClass, &step.State, &step.RowsDeleted, &step.RowsRetained,
			&step.ErrorClass, &step.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

// --- retention operations ---

func holdClause(nowArg, classArg int, userColumn string) string {
	return fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM retention_holds h WHERE `+holdActiveSQL+
		` AND (h.user_id = %s OR h.user_id = '*'))`, nowArg, classArg, userColumn, userColumn)
}

func (s *Store) CountRetentionCandidates(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID) (int, error) {
	if !domain.ValidDataClass(class) || class == domain.DataClassWildcard {
		return 0, ports.ErrInvalidInput
	}
	var query string
	var args []any
	switch class {
	case domain.DataClassTranscript:
		query = `SELECT count(*) FROM transcript_segments ts
			WHERE ts.retention_expires_at IS NOT NULL AND ts.retention_expires_at <= $1
			  AND ($2 = '' OR ts.user_id = $2)
			  AND ` + holdClause(3, 4, "ts.user_id")
		args = []any{cutoff.UTC(), string(userID), now.UTC(), class}
	case domain.DataClassCallHealth:
		query = `SELECT
			(SELECT count(*) FROM call_requests r
			 WHERE r.status IN ('completed','cancelled')
			   AND COALESCE(r.completed_at, r.cancelled_at, r.updated_at) <= $1
			   AND ($2 = '' OR r.user_id = $2)
			   AND NOT EXISTS (SELECT 1 FROM call_attempts a WHERE a.request_id = r.id
			       AND a.status IN ('preparing','scheduled','dialing','ringing','in_call'))
			   AND NOT EXISTS (SELECT 1 FROM transcript_segments ts WHERE ts.request_id = r.id)
			   AND ` + holdClause(3, 4, "r.user_id") + `) +
			(SELECT count(*) FROM call_cards c
			 WHERE c.created_at <= $1 AND ($2 = '' OR c.user_id = $2)
			   AND NOT EXISTS (SELECT 1 FROM call_requests r WHERE r.card_id = c.id)
			   AND ` + holdClause(3, 4, "c.user_id") + `)`
		args = []any{cutoff.UTC(), string(userID), now.UTC(), class}
	case domain.DataClassNotifications:
		query = `SELECT
			(SELECT count(*) FROM notification_events e
			 WHERE e.created_at <= $1 AND ($2 = '' OR e.user_id = $2)
			   AND ` + holdClause(3, 4, "e.user_id") + `) +
			(SELECT count(*) FROM notification_preferences p
			 WHERE p.updated_at <= $1 AND ($2 = '' OR p.user_id = $2)
			   AND ` + holdClause(3, 4, "p.user_id") + `)`
		args = []any{cutoff.UTC(), string(userID), now.UTC(), class}
	case domain.DataClassEmailSuppressions:
		query = `SELECT count(*) FROM email_suppressions e WHERE e.created_at <= $1
			AND NOT EXISTS (SELECT 1 FROM retention_holds h WHERE h.released_at IS NULL
			    AND (h.expires_at IS NULL OR h.expires_at > $2)
			    AND h.data_class IN ('email_suppressions','*') AND h.user_id='*')`
		args = []any{cutoff.UTC(), now.UTC()}
	case domain.DataClassLegalAcceptances:
		query = `SELECT count(*) FROM legal_acceptances a
			WHERE a.accepted_at <= $1 AND ($2 = '' OR a.user_id = $2)
			  AND ` + holdClause(3, 4, "a.user_id")
		args = []any{cutoff.UTC(), string(userID), now.UTC(), class}
	case domain.DataClassDataRights:
		query = `SELECT count(*) FROM account_data_exports x
			WHERE x.state='completed' AND COALESCE(x.completed_at, x.requested_at) <= $1
			  AND ($2 = '' OR x.user_id = $2)
			  AND ` + holdClause(3, 4, "x.user_id")
		args = []any{cutoff.UTC(), string(userID), now.UTC(), class}
	case domain.DataClassIdentitySession:
		query = `SELECT
			(SELECT count(*) FROM sessions s
			 WHERE s.expires_at <= $1 AND ($4 = '' OR s.user_id = $4)
			   AND ` + holdClause(2, 3, "s.user_id") + `) +
			(SELECT count(*) FROM identity_token_uses t
			 WHERE t.expires_at <= $1 AND $4 = ''
			   AND NOT EXISTS (SELECT 1 FROM retention_holds h WHERE h.released_at IS NULL
			       AND (h.expires_at IS NULL OR h.expires_at > $2)
			       AND h.data_class IN ($3, '*') AND h.user_id = '*'))`
		args = []any{cutoff.UTC(), now.UTC(), class, string(userID)}
	default:
		return 0, nil
	}
	var count int
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) DeleteRetentionBatch(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID, limit int) (int, error) {
	if !domain.ValidDataClass(class) || class == domain.DataClassWildcard {
		return 0, ports.ErrInvalidInput
	}
	if limit <= 0 {
		limit = 100
	}
	switch class {
	case domain.DataClassTranscript:
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM transcript_segments ts
			WHERE ts.id IN (
				SELECT ts.id FROM transcript_segments ts
				WHERE ts.retention_expires_at IS NOT NULL AND ts.retention_expires_at <= $1
				  AND ($2 = '' OR ts.user_id = $2)
				  AND `+holdClause(3, 4, "ts.user_id")+`
				ORDER BY ts.retention_expires_at, ts.id LIMIT $5)`,
			cutoff.UTC(), string(userID), now.UTC(), class, limit)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	case domain.DataClassCallHealth:
		return s.deleteCallHealthRetention(ctx, cutoff, now, userID, limit)
	case domain.DataClassNotifications:
		return s.deleteNotificationsRetention(ctx, cutoff, now, userID, limit)
	case domain.DataClassEmailSuppressions:
		var blocked bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM retention_holds h WHERE h.released_at IS NULL
			  AND (h.expires_at IS NULL OR h.expires_at > $1)
			  AND h.data_class IN ('email_suppressions','*') AND h.user_id='*')`, now.UTC()).Scan(&blocked); err != nil {
			return 0, err
		}
		if blocked {
			return 0, nil
		}
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM email_suppressions WHERE recipient_hash IN (
				SELECT recipient_hash FROM email_suppressions WHERE created_at <= $1
				ORDER BY created_at, recipient_hash LIMIT $2)`, cutoff.UTC(), limit)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	case domain.DataClassLegalAcceptances:
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM legal_acceptances a
			WHERE (a.user_id, a.document_id, a.document_version) IN (
				SELECT a.user_id, a.document_id, a.document_version FROM legal_acceptances a
				WHERE a.accepted_at <= $1 AND ($2 = '' OR a.user_id = $2)
				  AND `+holdClause(3, 4, "a.user_id")+`
				ORDER BY a.accepted_at, a.user_id, a.document_id LIMIT $5)`,
			cutoff.UTC(), string(userID), now.UTC(), class, limit)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	case domain.DataClassDataRights:
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM account_data_exports x
			WHERE x.id IN (
				SELECT x.id FROM account_data_exports x
				WHERE x.state='completed' AND COALESCE(x.completed_at, x.requested_at) <= $1
				  AND ($2 = '' OR x.user_id = $2)
				  AND `+holdClause(3, 4, "x.user_id")+`
				ORDER BY x.requested_at, x.id LIMIT $5)`,
			cutoff.UTC(), string(userID), now.UTC(), class, limit)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	case domain.DataClassIdentitySession:
		return s.deleteIdentitySessionRetention(ctx, cutoff, now, userID, limit)
	default:
		return 0, nil
	}
}

func (s *Store) deleteCallHealthRetention(ctx context.Context, cutoff, now time.Time, userID domain.UserID, limit int) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		SELECT r.id FROM call_requests r
		WHERE r.status IN ('completed','cancelled')
		  AND COALESCE(r.completed_at, r.cancelled_at, r.updated_at) <= $1
		  AND ($2 = '' OR r.user_id = $2)
		  AND NOT EXISTS (SELECT 1 FROM call_attempts a WHERE a.request_id = r.id
		      AND a.status IN ('preparing','scheduled','dialing','ringing','in_call'))
		  AND NOT EXISTS (SELECT 1 FROM transcript_segments ts WHERE ts.request_id = r.id)
		  AND `+holdClause(3, 4, "r.user_id")+`
		ORDER BY COALESCE(r.completed_at, r.cancelled_at, r.updated_at), r.id
		LIMIT $5 FOR UPDATE`, cutoff.UTC(), string(userID), now.UTC(), domain.DataClassCallHealth, limit)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	if len(ids) > 0 {
		for _, stmt := range []string{
			`DELETE FROM appointments WHERE request_id = ANY($1)`,
			`DELETE FROM call_attempts WHERE request_id = ANY($1)`,
			`DELETE FROM call_request_candidates WHERE request_id = ANY($1)`,
			`DELETE FROM call_request_consents WHERE request_id = ANY($1)`,
		} {
			tag, err := tx.Exec(ctx, stmt, ids)
			if err != nil {
				return 0, err
			}
			deleted += int(tag.RowsAffected())
		}
		var cardIDs []string
		cardRows, err := tx.Query(ctx,
			`SELECT DISTINCT card_id FROM call_requests WHERE id = ANY($1)`, ids)
		if err != nil {
			return 0, err
		}
		for cardRows.Next() {
			var cardID string
			if err := cardRows.Scan(&cardID); err != nil {
				cardRows.Close()
				return 0, err
			}
			cardIDs = append(cardIDs, cardID)
		}
		cardRows.Close()
		if err := cardRows.Err(); err != nil {
			return 0, err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM call_requests WHERE id = ANY($1)`, ids)
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
		if len(cardIDs) > 0 {
			tag, err = tx.Exec(ctx, `
				DELETE FROM call_cards c WHERE c.id = ANY($1)
				  AND NOT EXISTS (SELECT 1 FROM call_requests r WHERE r.card_id = c.id)`, cardIDs)
			if err != nil {
				return 0, err
			}
			deleted += int(tag.RowsAffected())
		}
	}
	// Standalone call cards (never requested) are the same call-health class and age by
	// their creation time. Held users/classes are skipped, as above.
	tag, err := tx.Exec(ctx, `
		DELETE FROM call_cards c WHERE c.id IN (
			SELECT c.id FROM call_cards c
			WHERE c.created_at <= $1 AND ($2 = '' OR c.user_id = $2)
			  AND NOT EXISTS (SELECT 1 FROM call_requests r WHERE r.card_id = c.id)
			  AND `+holdClause(3, 4, "c.user_id")+`
			ORDER BY c.created_at, c.id LIMIT $5)`,
		cutoff.UTC(), string(userID), now.UTC(), domain.DataClassCallHealth, limit)
	if err != nil {
		return 0, err
	}
	deleted += int(tag.RowsAffected())
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *Store) deleteNotificationsRetention(ctx context.Context, cutoff, now time.Time, userID domain.UserID, limit int) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		SELECT e.id FROM notification_events e
		WHERE e.created_at <= $1 AND ($2 = '' OR e.user_id = $2)
		  AND `+holdClause(3, 4, "e.user_id")+`
		ORDER BY e.created_at, e.id LIMIT $5`, cutoff.UTC(), string(userID), now.UTC(), domain.DataClassNotifications, limit)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	if len(ids) > 0 {
		for _, stmt := range []string{
			`DELETE FROM notification_email_outbox WHERE event_id = ANY($1)`,
			`DELETE FROM in_app_notifications WHERE event_id = ANY($1)`,
		} {
			tag, err := tx.Exec(ctx, stmt, ids)
			if err != nil {
				return 0, err
			}
			deleted += int(tag.RowsAffected())
		}
		tag, err := tx.Exec(ctx, `DELETE FROM notification_events WHERE id = ANY($1)`, ids)
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM notification_preferences p WHERE p.user_id IN (
			SELECT p.user_id FROM notification_preferences p
			WHERE p.updated_at <= $1 AND ($2 = '' OR p.user_id = $2)
			  AND `+holdClause(3, 4, "p.user_id")+`
			ORDER BY p.updated_at, p.user_id LIMIT $5)`,
		cutoff.UTC(), string(userID), now.UTC(), domain.DataClassNotifications, limit)
	if err != nil {
		return 0, err
	}
	deleted += int(tag.RowsAffected())
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *Store) deleteIdentitySessionRetention(ctx context.Context, cutoff, now time.Time, userID domain.UserID, limit int) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		SELECT s.token_hash FROM sessions s
		WHERE s.expires_at <= $1 AND ($2 = '' OR s.user_id = $2)
		  AND `+holdClause(3, 4, "s.user_id")+`
		ORDER BY s.expires_at, s.token_hash LIMIT $5`,
		cutoff.UTC(), string(userID), now.UTC(), domain.DataClassIdentitySession, limit)
	if err != nil {
		return 0, err
	}
	hashes := make([]string, 0)
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			rows.Close()
			return 0, err
		}
		hashes = append(hashes, hash)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	if len(hashes) > 0 {
		tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE token_hash = ANY($1)`, hashes)
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	}
	remaining := limit - len(hashes)
	if remaining > 0 && userID == "" {
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM retention_holds h WHERE h.released_at IS NULL
			  AND (h.expires_at IS NULL OR h.expires_at > $1)
			  AND h.data_class IN ($2, '*') AND h.user_id = '*')`,
			now.UTC(), domain.DataClassIdentitySession).Scan(&blocked); err != nil {
			return 0, err
		}
		if !blocked {
			tag, err := tx.Exec(ctx, `
				DELETE FROM identity_token_uses WHERE token_hash IN (
					SELECT token_hash FROM identity_token_uses WHERE expires_at <= $1
					ORDER BY expires_at, token_hash LIMIT $2)`, cutoff.UTC(), remaining)
			if err != nil {
				return 0, err
			}
			deleted += int(tag.RowsAffected())
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *Store) CountUserClass(ctx context.Context, userID domain.UserID, class string) (int, error) {
	var count int
	var err error
	switch class {
	case domain.DataClassTranscript:
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM transcript_segments WHERE user_id=$1`, string(userID)).Scan(&count)
	case domain.DataClassCallHealth:
		err = s.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM call_requests WHERE user_id=$1) +
			(SELECT count(*) FROM call_request_candidates c JOIN call_requests r ON r.id=c.request_id WHERE r.user_id=$1) +
			(SELECT count(*) FROM call_request_consents c JOIN call_requests r ON r.id=c.request_id WHERE r.user_id=$1) +
			(SELECT count(*) FROM call_attempts WHERE user_id=$1) +
			(SELECT count(*) FROM appointments WHERE user_id=$1) +
			(SELECT count(*) FROM call_cards WHERE user_id=$1)`, string(userID)).Scan(&count)
	case domain.DataClassNotifications:
		err = s.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM notification_events WHERE user_id=$1) +
			(SELECT count(*) FROM in_app_notifications WHERE user_id=$1) +
			(SELECT count(*) FROM notification_email_outbox WHERE user_id=$1) +
			(SELECT count(*) FROM notification_preferences WHERE user_id=$1)`, string(userID)).Scan(&count)
	case domain.DataClassLegalAcceptances:
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM legal_acceptances WHERE user_id=$1`, string(userID)).Scan(&count)
	case domain.DataClassDataRights:
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM account_data_exports WHERE user_id=$1`, string(userID)).Scan(&count)
	case domain.DataClassSupportRequests:
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM support_requests WHERE user_id=$1`, string(userID)).Scan(&count)
	case domain.DataClassFinancial:
		err = s.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM purchases WHERE user_id=$1) +
			(SELECT count(*) FROM credit_lots WHERE user_id=$1) +
			(SELECT count(*) FROM credit_reservations WHERE user_id=$1) +
			(SELECT count(*) FROM credit_ledger_entries WHERE user_id=$1)`, string(userID)).Scan(&count)
	case domain.DataClassIdentitySession:
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id=$1`, string(userID)).Scan(&count)
	}
	return count, err
}

func (s *Store) DeleteUserClass(ctx context.Context, userID domain.UserID, class string) (int, error) {
	switch class {
	case domain.DataClassTranscript:
		tag, err := s.pool.Exec(ctx, `DELETE FROM transcript_segments WHERE user_id=$1`, string(userID))
		return int(tag.RowsAffected()), err
	case domain.DataClassCallHealth:
		return s.deleteUserCallHealth(ctx, userID)
	case domain.DataClassNotifications:
		return s.deleteUserNotifications(ctx, userID)
	case domain.DataClassLegalAcceptances:
		tag, err := s.pool.Exec(ctx, `DELETE FROM legal_acceptances WHERE user_id=$1`, string(userID))
		return int(tag.RowsAffected()), err
	case domain.DataClassDataRights:
		tag, err := s.pool.Exec(ctx, `DELETE FROM account_data_exports WHERE user_id=$1`, string(userID))
		return int(tag.RowsAffected()), err
	case domain.DataClassSupportRequests:
		// Support-request events and operator audit are retained support audit and have
		// no request-row foreign key, so this removes only the owner's request rows.
		tag, err := s.pool.Exec(ctx, `DELETE FROM support_requests WHERE user_id=$1`, string(userID))
		return int(tag.RowsAffected()), err
	case domain.DataClassIdentitySession:
		tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, string(userID))
		return int(tag.RowsAffected()), err
	default:
		return 0, nil
	}
}

func (s *Store) deleteUserCallHealth(ctx context.Context, userID domain.UserID) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT id, card_id FROM call_requests WHERE user_id=$1`, string(userID))
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0)
	cardIDs := make([]string, 0)
	for rows.Next() {
		var id, cardID string
		if err := rows.Scan(&id, &cardID); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
		cardIDs = append(cardIDs, cardID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	if len(ids) > 0 {
		for _, stmt := range []string{
			`DELETE FROM appointments WHERE user_id=$1 OR request_id = ANY($2)`,
			`DELETE FROM call_attempts WHERE user_id=$1 OR request_id = ANY($2)`,
			`DELETE FROM call_request_candidates WHERE request_id = ANY($2)`,
			`DELETE FROM call_request_consents WHERE request_id = ANY($2)`,
		} {
			tag, err := tx.Exec(ctx, stmt, string(userID), ids)
			if err != nil {
				return 0, err
			}
			deleted += int(tag.RowsAffected())
		}
		tag, err := tx.Exec(ctx, `DELETE FROM call_requests WHERE user_id=$1`, string(userID))
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	} else {
		// Appointments without a request are not expected, but delete by owner anyway.
		tag, err := tx.Exec(ctx, `DELETE FROM appointments WHERE user_id=$1`, string(userID))
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `DELETE FROM call_attempts WHERE user_id=$1`, string(userID))
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	}
	if len(cardIDs) > 0 {
		seen := make(map[string]bool, len(cardIDs))
		unique := make([]string, 0, len(cardIDs))
		for _, id := range cardIDs {
			if !seen[id] {
				seen[id] = true
				unique = append(unique, id)
			}
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM call_cards c WHERE c.id = ANY($1)
			  AND NOT EXISTS (SELECT 1 FROM call_requests r WHERE r.card_id = c.id)`, unique)
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	}
	tag, err := tx.Exec(ctx, `DELETE FROM call_cards WHERE user_id=$1`, string(userID))
	if err != nil {
		return 0, err
	}
	deleted += int(tag.RowsAffected())
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *Store) deleteUserNotifications(ctx context.Context, userID domain.UserID) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	deleted := 0
	for _, stmt := range []string{
		`DELETE FROM notification_email_outbox WHERE user_id=$1`,
		`DELETE FROM in_app_notifications WHERE user_id=$1`,
		`DELETE FROM notification_events WHERE user_id=$1`,
		`DELETE FROM notification_preferences WHERE user_id=$1`,
	} {
		tag, err := tx.Exec(ctx, stmt, string(userID))
		if err != nil {
			return 0, err
		}
		deleted += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

// --- retention runs and lease ---

func (s *Store) CreateRetentionRun(ctx context.Context, run domain.RetentionRun) error {
	if run.ID == "" {
		run.ID = domain.NewRetentionRunID()
	}
	counts := run.Counts
	if counts == nil {
		counts = map[string]int{}
	}
	data, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO retention_runs
			(id, policy_version, started_at, completed_at, dry_run, state, counts, error_class, actor, reason)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		run.ID, run.PolicyVersion, run.StartedAt.UTC(), run.CompletedAt, run.DryRun, run.State,
		data, run.ErrorClass, run.Actor, run.Reason)
	return err
}

func (s *Store) FinishRetentionRun(ctx context.Context, id, stateName, errorClass string, counts map[string]int, at time.Time) error {
	if counts == nil {
		counts = map[string]int{}
	}
	data, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE retention_runs SET state=$2, error_class=$3, counts=$4, completed_at=$5 WHERE id=$1`,
		id, stateName, errorClass, data, at.UTC())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotFound
	}
	return nil
}

func (s *Store) ListRetentionRuns(ctx context.Context, limit int) ([]domain.RetentionRun, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, policy_version, started_at, completed_at, dry_run, state, counts, error_class, actor, reason
		FROM retention_runs ORDER BY started_at DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.RetentionRun, 0)
	for rows.Next() {
		var run domain.RetentionRun
		var counts []byte
		if err := rows.Scan(&run.ID, &run.PolicyVersion, &run.StartedAt, &run.CompletedAt, &run.DryRun,
			&run.State, &counts, &run.ErrorClass, &run.Actor, &run.Reason); err != nil {
			return nil, err
		}
		if len(counts) > 0 {
			_ = json.Unmarshal(counts, &run.Counts)
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (s *Store) ClaimRetentionLease(ctx context.Context, owner string, now, until time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO retention_scheduler_lease (id, owner, lease_until, updated_at)
		VALUES ('retention', $1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET owner=EXCLUDED.owner, lease_until=EXCLUDED.lease_until,
			updated_at=EXCLUDED.updated_at
		WHERE retention_scheduler_lease.owner = $1 OR retention_scheduler_lease.lease_until < $3`,
		owner, until.UTC(), now.UTC())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) ReleaseRetentionLease(ctx context.Context, owner string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM retention_scheduler_lease WHERE id='retention' AND owner=$1`, owner)
	return err
}

// --- export audit ---

func (s *Store) CreateAccountDataExport(ctx context.Context, export domain.AccountDataExport) error {
	if export.ID == "" {
		export.ID = domain.NewAccountDataExportID()
	}
	counts := export.Counts
	if counts == nil {
		counts = map[string]int{}
	}
	data, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO account_data_exports
			(id, user_id, format_version, requested_at, completed_at, byte_size, state, error_class, counts)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		export.ID, string(export.UserID), export.FormatVersion, export.RequestedAt.UTC(), export.CompletedAt,
		export.ByteSize, export.State, export.ErrorClass, data)
	return err
}

func (s *Store) CompleteAccountDataExport(ctx context.Context, id, stateName, errorClass string, byteSize int64, counts map[string]int, at time.Time) error {
	if counts == nil {
		counts = map[string]int{}
	}
	data, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE account_data_exports SET state=$2, error_class=$3, byte_size=$4, counts=$5, completed_at=$6
		WHERE id=$1`, id, stateName, errorClass, byteSize, data, at.UTC())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNotFound
	}
	return nil
}

func (s *Store) ListAccountDataExports(ctx context.Context, userID domain.UserID, limit int) ([]domain.AccountDataExport, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, format_version, requested_at, completed_at, byte_size, state, error_class, counts
		FROM account_data_exports
		WHERE ($1 = '' OR user_id = $1)
		ORDER BY requested_at DESC, id DESC LIMIT $2`, string(userID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AccountDataExport, 0)
	for rows.Next() {
		var export domain.AccountDataExport
		var uid string
		var counts []byte
		if err := rows.Scan(&export.ID, &uid, &export.FormatVersion, &export.RequestedAt, &export.CompletedAt,
			&export.ByteSize, &export.State, &export.ErrorClass, &counts); err != nil {
			return nil, err
		}
		export.UserID = domain.UserID(uid)
		if len(counts) > 0 {
			_ = json.Unmarshal(counts, &export.Counts)
		}
		out = append(out, export)
	}
	return out, rows.Err()
}

// --- restrictions ---

func (s *Store) FindActiveAccountRestriction(ctx context.Context, userID domain.UserID, scope string, now time.Time) (domain.AccountRestriction, bool, error) {
	var r domain.AccountRestriction
	var uid string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, scope, reason_code, ticket_ref, actor, created_at, expires_at, released_at, released_by
		FROM account_restrictions
		WHERE user_id=$1 AND scope=$2 AND released_at IS NULL AND (expires_at IS NULL OR expires_at > $3)`,
		string(userID), scope, now.UTC(),
	).Scan(&uid, &r.Scope, &r.ReasonCode, &r.TicketRef, &r.Actor, &r.CreatedAt, &r.ExpiresAt, &r.ReleasedAt, &r.ReleasedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccountRestriction{}, false, nil
	}
	if err != nil {
		return domain.AccountRestriction{}, false, err
	}
	r.UserID = domain.UserID(uid)
	return r, true, nil
}

func (s *Store) UpsertAccountRestriction(ctx context.Context, restriction domain.AccountRestriction) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO account_restrictions
			(user_id, scope, reason_code, ticket_ref, actor, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (user_id, scope) DO UPDATE SET
			reason_code=EXCLUDED.reason_code, ticket_ref=EXCLUDED.ticket_ref, actor=EXCLUDED.actor,
			created_at=EXCLUDED.created_at, expires_at=EXCLUDED.expires_at,
			released_at=NULL, released_by=''`,
		string(restriction.UserID), restriction.Scope, restriction.ReasonCode, restriction.TicketRef,
		restriction.Actor, restriction.CreatedAt.UTC(), restriction.ExpiresAt)
	return err
}

func (s *Store) ReleaseAccountRestriction(ctx context.Context, userID domain.UserID, scope, releasedBy string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE account_restrictions SET released_at=$3, released_by=$4
		WHERE user_id=$1 AND scope=$2 AND released_at IS NULL`,
		string(userID), scope, at.UTC(), releasedBy)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM account_restrictions WHERE user_id=$1 AND scope=$2)`,
			string(userID), scope).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ports.ErrNotFound
		}
	}
	return nil
}

func (s *Store) ListAccountRestrictions(ctx context.Context) ([]domain.AccountRestriction, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT user_id, scope, reason_code, ticket_ref, actor, created_at, expires_at, released_at, released_by
		FROM account_restrictions ORDER BY user_id, scope`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AccountRestriction, 0)
	for rows.Next() {
		var r domain.AccountRestriction
		var uid string
		if err := rows.Scan(&uid, &r.Scope, &r.ReasonCode, &r.TicketRef, &r.Actor, &r.CreatedAt,
			&r.ExpiresAt, &r.ReleasedAt, &r.ReleasedBy); err != nil {
			return nil, err
		}
		r.UserID = domain.UserID(uid)
		out = append(out, r)
	}
	return out, rows.Err()
}
