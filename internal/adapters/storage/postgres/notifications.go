package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// NotificationStore returns the Postgres notification store (the Store itself).
func (s *Store) NotificationStore() ports.NotificationStore { return s }

// NotificationSource returns the read-only Stage 4 fact source.
func (s *Store) NotificationSource() ports.NotificationSource { return s }

var _ ports.NotificationStore = (*Store)(nil)
var _ ports.NotificationSource = (*Store)(nil)

func (s *Store) EnqueueNotification(ctx context.Context, event domain.NotificationEvent, channels ports.NotificationChannels) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var insertedID string
	err = tx.QueryRow(ctx, `
		INSERT INTO notification_events
			(id, user_id, kind, subject_type, subject_id, outcome, credit_expires_at, occurred_at, created_at, dedupe_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (dedupe_key) DO NOTHING
		RETURNING id`,
		event.ID, string(event.UserID), string(event.Kind), string(event.SubjectType), event.SubjectID,
		string(event.Outcome), event.CreditExpiresAt, event.OccurredAt.UTC(), event.CreatedAt.UTC(), event.DedupeKey,
	).Scan(&insertedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, tx.Commit(ctx)
	}
	if err != nil {
		return false, err
	}
	if channels.InApp {
		if _, err := tx.Exec(ctx, `
			INSERT INTO in_app_notifications
				(id, event_id, user_id, kind, outcome, subject_type, subject_id, credit_expires_at, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			domain.NewInAppNotificationID(), event.ID, string(event.UserID), string(event.Kind),
			string(event.Outcome), string(event.SubjectType), event.SubjectID, event.CreditExpiresAt,
			event.CreatedAt.UTC(),
		); err != nil {
			return false, err
		}
	}
	if channels.Email {
		if _, err := tx.Exec(ctx, `
			INSERT INTO notification_email_outbox
				(id, event_id, user_id, kind, state, attempts, next_attempt_at, created_at, updated_at)
			VALUES ($1,$2,$3,$4,'pending',0,$5,$6,$6)`,
			domain.NewEmailOutboxID(), event.ID, string(event.UserID), string(event.Kind),
			event.CreatedAt.UTC(), event.CreatedAt.UTC(),
		); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) GetNotificationPreference(ctx context.Context, userID domain.UserID) (domain.NotificationPreference, bool, error) {
	var pref domain.NotificationPreference
	var categories string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, locale, call_outcomes_email, call_outcomes_in_app,
		       credit_expiry_email, credit_expiry_in_app, category_preferences, updated_at
		FROM notification_preferences WHERE user_id=$1`, string(userID),
	).Scan(&pref.UserID, &pref.Locale, &pref.CallOutcomesEmail, &pref.CallOutcomesInApp,
		&pref.CreditExpiryEmail, &pref.CreditExpiryInApp, &categories, &pref.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NotificationPreference{}, false, nil
	}
	if err != nil {
		return domain.NotificationPreference{}, false, err
	}
	if categories != "" {
		if err := json.Unmarshal([]byte(categories), &pref.CategoryPreferences); err != nil {
			return domain.NotificationPreference{}, false, errors.New("postgres notifications: invalid category preferences")
		}
	}
	if pref.CategoryPreferences == nil {
		pref.CategoryPreferences = map[string]domain.NotificationCategoryPreference{}
	}
	return pref, true, nil
}

func (s *Store) SaveNotificationPreference(ctx context.Context, pref domain.NotificationPreference) error {
	categories := pref.CategoryPreferences
	if categories == nil {
		categories = map[string]domain.NotificationCategoryPreference{}
	}
	encoded, err := json.Marshal(categories)
	if err != nil {
		return errors.New("postgres notifications: encode category preferences")
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO notification_preferences
			(user_id, locale, call_outcomes_email, call_outcomes_in_app, credit_expiry_email, credit_expiry_in_app, category_preferences, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (user_id) DO UPDATE SET
			locale=EXCLUDED.locale,
			call_outcomes_email=EXCLUDED.call_outcomes_email,
			call_outcomes_in_app=EXCLUDED.call_outcomes_in_app,
			credit_expiry_email=EXCLUDED.credit_expiry_email,
			credit_expiry_in_app=EXCLUDED.credit_expiry_in_app,
			category_preferences=EXCLUDED.category_preferences,
			updated_at=EXCLUDED.updated_at`,
		string(pref.UserID), pref.Locale, pref.CallOutcomesEmail, pref.CallOutcomesInApp,
		pref.CreditExpiryEmail, pref.CreditExpiryInApp, string(encoded), pref.UpdatedAt.UTC())
	return err
}

func (s *Store) ListInAppNotifications(ctx context.Context, userID domain.UserID, limit int, cursor string) ([]domain.InAppNotification, string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, event_id, user_id, kind, outcome, subject_type, subject_id, credit_expires_at, created_at, read_at
		FROM in_app_notifications
		WHERE user_id=$1 AND ($2='' OR (created_at, id) < (
			SELECT created_at, id FROM in_app_notifications WHERE id=$2 AND user_id=$1))
		ORDER BY created_at DESC, id DESC LIMIT $3`, string(userID), cursor, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := make([]domain.InAppNotification, 0, limit)
	for rows.Next() {
		var item domain.InAppNotification
		if err := rows.Scan(&item.ID, &item.EventID, &item.UserID, &item.Kind, &item.Outcome,
			&item.SubjectType, &item.SubjectID, &item.CreditExpiresAt, &item.CreatedAt, &item.ReadAt); err != nil {
			return nil, "", err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1].ID
	}
	return items, next, nil
}

// ListNotificationEventsForUser is the owner-scoped event read used by the data export.
func (s *Store) ListNotificationEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.NotificationEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, kind, subject_type, subject_id, outcome, credit_expires_at,
		       occurred_at, created_at, dedupe_key
		FROM notification_events
		WHERE user_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, string(userID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.NotificationEvent, 0)
	for rows.Next() {
		var event domain.NotificationEvent
		if err := rows.Scan(&event.ID, &event.UserID, &event.Kind, &event.SubjectType, &event.SubjectID,
			&event.Outcome, &event.CreditExpiresAt, &event.OccurredAt, &event.CreatedAt, &event.DedupeKey); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

func (s *Store) MarkInAppNotificationRead(ctx context.Context, userID domain.UserID, id string, now time.Time) (domain.InAppNotification, error) {
	var item domain.InAppNotification
	err := s.pool.QueryRow(ctx, `
		UPDATE in_app_notifications SET read_at=COALESCE(read_at,$3)
		WHERE id=$1 AND user_id=$2
		RETURNING id, event_id, user_id, kind, outcome, subject_type, subject_id, credit_expires_at, created_at, read_at`,
		id, string(userID), now.UTC(),
	).Scan(&item.ID, &item.EventID, &item.UserID, &item.Kind, &item.Outcome,
		&item.SubjectType, &item.SubjectID, &item.CreditExpiresAt, &item.CreatedAt, &item.ReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.InAppNotification{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.InAppNotification{}, err
	}
	return item, nil
}

func (s *Store) ClaimEmailOutbox(ctx context.Context, now, leaseUntil time.Time, owner string, limit, maxAttempts int) ([]domain.EmailOutboxItem, error) {
	if limit <= 0 {
		limit = 20
	}
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Terminalize due/lease-expired rows that already consumed the last attempt. This
	// mirrors the local adapter so a crash while "sending" at max attempts cannot leave
	// a permanently stuck row.
	if _, err := tx.Exec(ctx, `
		UPDATE notification_email_outbox
		SET state='failed', last_error_class='attempts_exhausted',
		    lease_owner='', lease_until=NULL, updated_at=$1
		WHERE attempts >= $2 AND (
			(state IN ('pending','retry') AND next_attempt_at <= $1)
			OR (state = 'sending' AND lease_until IS NOT NULL AND lease_until <= $1)
		)`, now.UTC(), maxAttempts); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		WITH candidates AS (
			SELECT id FROM notification_email_outbox
			WHERE attempts < $5 AND (
				(state IN ('pending','retry') AND next_attempt_at <= $1)
				OR (state = 'sending' AND lease_until IS NOT NULL AND lease_until <= $1)
			)
			ORDER BY next_attempt_at, id
			LIMIT $4
			FOR UPDATE SKIP LOCKED
		)
		UPDATE notification_email_outbox o
		SET state='sending', attempts=o.attempts+1, lease_owner=$2, lease_until=$3, updated_at=$1
		FROM candidates c WHERE o.id=c.id
		RETURNING o.id, o.event_id, o.user_id, o.kind, o.state, o.attempts, o.next_attempt_at,
		          o.lease_owner, o.lease_until, o.last_error_class, o.provider_message_id,
		          o.recipient_hash, o.created_at, o.updated_at, o.sent_at`,
		now.UTC(), owner, leaseUntil.UTC(), limit, maxAttempts)
	if err != nil {
		return nil, err
	}
	items := make([]domain.EmailOutboxItem, 0, limit)
	for rows.Next() {
		var item domain.EmailOutboxItem
		if err := rows.Scan(&item.ID, &item.EventID, &item.UserID, &item.Kind, &item.State,
			&item.Attempts, &item.NextAttemptAt, &item.LeaseOwner, &item.LeaseUntil,
			&item.LastErrorClass, &item.ProviderMessageID, &item.RecipientHash,
			&item.CreatedAt, &item.UpdatedAt, &item.SentAt); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) updateEmail(ctx context.Context, id, owner, query string, args ...any) error {
	args = append(args, id, owner)
	tag, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrConflict
	}
	return nil
}

func (s *Store) MarkEmailSent(ctx context.Context, id, owner, providerMessageID, recipientHash string, now time.Time) error {
	return s.updateEmail(ctx, id, owner, `
		UPDATE notification_email_outbox
		SET state='sent', provider_message_id=$1, recipient_hash=$2, last_error_class='',
		    lease_owner='', lease_until=NULL, sent_at=$3, updated_at=$3
		WHERE id=$4 AND lease_owner=$5 AND state='sending'`,
		providerMessageID, recipientHash, now.UTC())
}

func (s *Store) MarkEmailRetry(ctx context.Context, id, owner, errorClass string, now, retryAt time.Time) error {
	return s.updateEmail(ctx, id, owner, `
		UPDATE notification_email_outbox
		SET state='retry', last_error_class=$1, next_attempt_at=$2,
		    lease_owner='', lease_until=NULL, updated_at=$3
		WHERE id=$4 AND lease_owner=$5 AND state='sending'`,
		errorClass, retryAt.UTC(), now.UTC())
}

func (s *Store) MarkEmailFailed(ctx context.Context, id, owner, errorClass string, now time.Time) error {
	return s.updateEmail(ctx, id, owner, `
		UPDATE notification_email_outbox
		SET state='failed', last_error_class=$1, lease_owner='', lease_until=NULL, updated_at=$2
		WHERE id=$3 AND lease_owner=$4 AND state='sending'`,
		errorClass, now.UTC())
}

func (s *Store) MarkEmailSuppressed(ctx context.Context, id, owner, reason string, now time.Time) error {
	return s.updateEmail(ctx, id, owner, `
		UPDATE notification_email_outbox
		SET state='suppressed', last_error_class=$1, lease_owner='', lease_until=NULL, updated_at=$2
		WHERE id=$3 AND lease_owner=$4 AND state='sending'`,
		reason, now.UTC())
}

func (s *Store) MarkEmailCancelled(ctx context.Context, id, owner string, now time.Time) error {
	return s.updateEmail(ctx, id, owner, `
		UPDATE notification_email_outbox
		SET state='cancelled', lease_owner='', lease_until=NULL, updated_at=$1
		WHERE id=$2 AND lease_owner=$3 AND state='sending'`,
		now.UTC())
}

func (s *Store) CancelPendingEmailsForUser(ctx context.Context, userID domain.UserID, now time.Time) (int, error) {
	return s.CancelPendingEmailsForUserKinds(ctx, userID, nil, now)
}

func (s *Store) CancelPendingEmailsForUserKinds(ctx context.Context, userID domain.UserID, kinds []domain.NotificationKind, now time.Time) (int, error) {
	kindStrings := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		kindStrings = append(kindStrings, string(kind))
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE notification_email_outbox
		SET state='cancelled', lease_owner='', lease_until=NULL, updated_at=$2
		WHERE user_id=$1 AND state IN ('pending','retry')
		  AND (cardinality($3::text[]) = 0 OR kind = ANY($3::text[]))`,
		string(userID), now.UTC(), kindStrings)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) FindEmailByProviderMessageID(ctx context.Context, providerMessageID string) (domain.EmailOutboxItem, bool, error) {
	var item domain.EmailOutboxItem
	err := s.pool.QueryRow(ctx, `
		SELECT id, event_id, user_id, kind, state, attempts, next_attempt_at, lease_owner, lease_until,
		       last_error_class, provider_message_id, recipient_hash, created_at, updated_at, sent_at
		FROM notification_email_outbox WHERE provider_message_id=$1 LIMIT 1`, providerMessageID,
	).Scan(&item.ID, &item.EventID, &item.UserID, &item.Kind, &item.State, &item.Attempts,
		&item.NextAttemptAt, &item.LeaseOwner, &item.LeaseUntil, &item.LastErrorClass,
		&item.ProviderMessageID, &item.RecipientHash, &item.CreatedAt, &item.UpdatedAt, &item.SentAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmailOutboxItem{}, false, nil
	}
	if err != nil {
		return domain.EmailOutboxItem{}, false, err
	}
	return item, true, nil
}

func (s *Store) RecordEmailSuppression(ctx context.Context, suppression domain.EmailSuppression) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO email_suppressions (recipient_hash, reason, source, created_at)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (recipient_hash) DO UPDATE SET
			reason=EXCLUDED.reason, source=EXCLUDED.source, created_at=EXCLUDED.created_at`,
		suppression.RecipientHash, suppression.Reason, suppression.Source, suppression.CreatedAt.UTC())
	return err
}

func (s *Store) FindEmailSuppression(ctx context.Context, recipientHash string) (domain.EmailSuppression, bool, error) {
	var sup domain.EmailSuppression
	err := s.pool.QueryRow(ctx, `
		SELECT recipient_hash, reason, source, created_at FROM email_suppressions WHERE recipient_hash=$1`,
		recipientHash,
	).Scan(&sup.RecipientHash, &sup.Reason, &sup.Source, &sup.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmailSuppression{}, false, nil
	}
	if err != nil {
		return domain.EmailSuppression{}, false, err
	}
	return sup, true, nil
}

func (s *Store) SuppressPendingEmailsByHash(ctx context.Context, recipientHash, reason string, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE notification_email_outbox
		SET state='suppressed', last_error_class='recipient_suppressed',
		    lease_owner='', lease_until=NULL, updated_at=$2
		WHERE state IN ('pending','retry') AND recipient_hash=$1`, recipientHash, now.UTC())
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) GetSourceWatermark(ctx context.Context, source string) (ports.SourceWatermark, bool, error) {
	var wm ports.SourceWatermark
	err := s.pool.QueryRow(ctx, `
		SELECT source, watermark_at, watermark_id, updated_at FROM notification_source_state WHERE source=$1`,
		source,
	).Scan(&wm.Source, &wm.At, &wm.ID, &wm.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.SourceWatermark{}, false, nil
	}
	if err != nil {
		return ports.SourceWatermark{}, false, err
	}
	return wm, true, nil
}

func (s *Store) InitSourceWatermark(ctx context.Context, source string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
		VALUES ($1,$2,'',$2) ON CONFLICT (source) DO NOTHING`, source, at.UTC())
	return err
}

func (s *Store) SetSourceWatermark(ctx context.Context, source string, at time.Time, id string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (source) DO UPDATE SET watermark_at=EXCLUDED.watermark_at,
			watermark_id=EXCLUDED.watermark_id, updated_at=EXCLUDED.updated_at`,
		source, at.UTC(), id)
	return err
}

func (s *Store) ClaimNotificationDispatchLease(ctx context.Context, owner string, now, until time.Time) (bool, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO notification_dispatch_lease (id, owner, lease_until, updated_at)
		VALUES ('dispatcher',$1,$2,$3)
		ON CONFLICT (id) DO UPDATE SET owner=EXCLUDED.owner, lease_until=EXCLUDED.lease_until,
			updated_at=EXCLUDED.updated_at
		WHERE notification_dispatch_lease.lease_until <= $3
		   OR notification_dispatch_lease.owner = EXCLUDED.owner
		RETURNING id`, owner, until.UTC(), now.UTC()).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) ReleaseNotificationDispatchLease(ctx context.Context, owner string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM notification_dispatch_lease WHERE id='dispatcher' AND owner=$1`, owner)
	return err
}

func (s *Store) EmailOutboxOldest(ctx context.Context) (map[domain.EmailOutboxState]time.Time, error) {
	rows, err := s.pool.Query(ctx, `SELECT state, min(created_at) FROM notification_email_outbox GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.EmailOutboxState]time.Time{}
	for rows.Next() {
		var state domain.EmailOutboxState
		var oldest time.Time
		if err := rows.Scan(&state, &oldest); err != nil {
			return nil, err
		}
		out[state] = oldest
	}
	return out, rows.Err()
}

func (s *Store) EmailOutboxCounts(ctx context.Context) (map[domain.EmailOutboxState]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT state, count(*) FROM notification_email_outbox GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.EmailOutboxState]int{}
	for rows.Next() {
		var state domain.EmailOutboxState
		var count int
		if err := rows.Scan(&state, &count); err != nil {
			return nil, err
		}
		out[state] = count
	}
	return out, rows.Err()
}

// --- read-only source facts ------------------------------------------------------

func (s *Store) ListCompletedCallOutcomeFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CallOutcomeFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.user_id, r.completed_at,
		       COALESCE(r.outcome->>'kind',''), COALESCE(r.outcome->>'abort_source','')
		FROM call_requests r
		WHERE r.status='completed' AND r.completed_at IS NOT NULL
		  AND (r.completed_at, r.id) > ($1,$2) AND r.completed_at <= $3
		ORDER BY r.completed_at, r.id LIMIT $4`,
		afterAt.UTC(), afterID, until.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := make([]domain.CallOutcomeFact, 0)
	for rows.Next() {
		var fact domain.CallOutcomeFact
		var kind string
		if err := rows.Scan(&fact.RequestID, &fact.UserID, &fact.CompletedAt, &kind, &fact.AbortSource); err != nil {
			return nil, err
		}
		switch kind {
		case "booked":
			fact.Outcome = domain.NotifyOutcomeBooked
		case "callback_needed":
			fact.Outcome = domain.NotifyOutcomeCallbackNeeded
		case "failed":
			fact.Outcome = domain.NotifyOutcomeFailed
		case "aborted":
			fact.Outcome = domain.NotifyOutcomeAborted
		default:
			continue
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

func (s *Store) ListCreditExpiryFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CreditExpiryFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.lot_id, e.user_id, l.expires_at, e.credits, e.created_at
		FROM credit_ledger_entries e JOIN credit_lots l ON l.id=e.lot_id
		WHERE e.kind='expire' AND (e.created_at, e.id) > ($1,$2) AND e.created_at <= $3
		ORDER BY e.created_at, e.id LIMIT $4`,
		afterAt.UTC(), afterID, until.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := make([]domain.CreditExpiryFact, 0)
	for rows.Next() {
		var fact domain.CreditExpiryFact
		if err := rows.Scan(&fact.LedgerEntryID, &fact.LotID, &fact.UserID, &fact.ExpiresAt, &fact.Credits, &fact.OccurredAt); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

func (s *Store) ListCreditReminderFacts(ctx context.Context, now time.Time, lead time.Duration, limit int) ([]domain.CreditReminderFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.user_id, l.expires_at,
		       COALESCE(SUM(CASE
		           WHEN e.kind IN ('grant','release','adjustment') THEN e.credits
		           WHEN e.kind IN ('reserve','expire','refund') THEN -e.credits
		           ELSE 0 END), 0) AS available
		FROM credit_lots l
		LEFT JOIN credit_ledger_entries e ON e.lot_id=l.id
		LEFT JOIN purchases p ON p.id=l.purchase_id
		WHERE l.expires_at > $1 AND l.expires_at <= $2
		  AND (l.purchase_id IS NULL OR p.status NOT IN ('refunded','chargeback_lost'))
		GROUP BY l.id, l.user_id, l.expires_at, l.credits_granted
		HAVING COALESCE(SUM(CASE
		           WHEN e.kind IN ('grant','release','adjustment') THEN e.credits
		           WHEN e.kind IN ('reserve','expire','refund') THEN -e.credits
		           ELSE 0 END), 0) > 0
		ORDER BY l.expires_at, l.id LIMIT $3`,
		now.UTC(), now.Add(lead).UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := make([]domain.CreditReminderFact, 0)
	for rows.Next() {
		var fact domain.CreditReminderFact
		if err := rows.Scan(&fact.LotID, &fact.UserID, &fact.ExpiresAt, &fact.Available); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

func (s *Store) ListWithdrawalReceivedFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, created_at, status
		FROM withdrawal_requests
		WHERE (created_at, id) > ($1,$2) AND created_at <= $3
		ORDER BY created_at, id LIMIT $4`,
		afterAt.UTC(), afterID, until.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := make([]domain.WithdrawalNotificationFact, 0)
	for rows.Next() {
		var fact domain.WithdrawalNotificationFact
		if err := rows.Scan(&fact.RequestID, &fact.UserID, &fact.OccurredAt, &fact.Status); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

func (s *Store) ListWithdrawalStatusFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, closed_at, status
		FROM withdrawal_requests
		WHERE status IN ('refunded','closed_no_refund','rejected') AND closed_at IS NOT NULL
		  AND (closed_at, id) > ($1,$2) AND closed_at <= $3
		ORDER BY closed_at, id LIMIT $4`,
		afterAt.UTC(), afterID, until.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := make([]domain.WithdrawalNotificationFact, 0)
	for rows.Next() {
		var fact domain.WithdrawalNotificationFact
		if err := rows.Scan(&fact.RequestID, &fact.UserID, &fact.OccurredAt, &fact.Status); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

func (s *Store) SyncSourceEnablement(ctx context.Context, marker, source string, enabled bool, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now = now.UTC()
	// Serialize first enablement per marker even when the marker row does not exist yet.
	// A row lock alone cannot lock an absent row; the advisory xact lock covers both
	// concurrent process starts and the absent-row case.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, marker); err != nil {
		return err
	}
	var markerID string
	err = tx.QueryRow(ctx, `SELECT watermark_id FROM notification_source_state WHERE source=$1 FOR UPDATE`, marker).Scan(&markerID)
	markerExists := true
	if errors.Is(err, pgx.ErrNoRows) {
		markerExists = false
	} else if err != nil {
		return err
	}
	var sourceExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification_source_state WHERE source=$1)`, source).Scan(&sourceExists); err != nil {
		return err
	}
	upsertMarker := func(id string) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
			VALUES ($1,$2,$3,$4)
			ON CONFLICT (source) DO UPDATE SET watermark_at=EXCLUDED.watermark_at, watermark_id=EXCLUDED.watermark_id, updated_at=EXCLUDED.updated_at`,
			marker, now, id, now)
		return err
	}
	if enabled {
		switch {
		case !markerExists && sourceExists:
			// Adoption: preserve the existing source cursor across upgrade.
			if err := upsertMarker("enabled"); err != nil {
				return err
			}
		case !markerExists:
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
				VALUES ($1,$2,'',$3)
				ON CONFLICT (source) DO UPDATE SET watermark_at=EXCLUDED.watermark_at, watermark_id='', updated_at=EXCLUDED.updated_at`,
				source, now, now); err != nil {
				return err
			}
			if err := upsertMarker("enabled"); err != nil {
				return err
			}
		case markerID != "enabled":
			// Re-enablement after a disabled period starts a fresh window.
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
				VALUES ($1,$2,'',$3)
				ON CONFLICT (source) DO UPDATE SET watermark_at=EXCLUDED.watermark_at, watermark_id='', updated_at=EXCLUDED.updated_at`,
				source, now, now); err != nil {
				return err
			}
			if err := upsertMarker("enabled"); err != nil {
				return err
			}
		case !sourceExists:
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_source_state (source, watermark_at, watermark_id, updated_at)
				VALUES ($1,$2,'',$3)
				ON CONFLICT (source) DO NOTHING`, source, now, now); err != nil {
				return err
			}
			if err := upsertMarker("enabled"); err != nil {
				return err
			}
		}
	} else if !markerExists {
		if err := upsertMarker("disabled"); err != nil {
			return err
		}
	} else if markerID == "enabled" {
		if err := upsertMarker("disabled"); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SuppressPendingEmailsForUser(ctx context.Context, userID domain.UserID, reason string, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE notification_email_outbox
		SET state='suppressed', last_error_class=$2, updated_at=$3
		WHERE user_id=$1 AND state IN ('pending','retry')`, string(userID), reason, now.UTC())
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) RecordPendingEmailFeedback(ctx context.Context, providerMessageID, kind string, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO email_feedback_pending (provider_message_id, kind, created_at)
		VALUES ($1,$2,$3) ON CONFLICT (provider_message_id) DO NOTHING`,
		providerMessageID, kind, now.UTC())
	return err
}

func (s *Store) GetPendingEmailFeedback(ctx context.Context, providerMessageID string) (domain.PendingEmailFeedback, bool, error) {
	var item domain.PendingEmailFeedback
	err := s.pool.QueryRow(ctx, `
		SELECT provider_message_id, kind, created_at FROM email_feedback_pending WHERE provider_message_id=$1`,
		providerMessageID).Scan(&item.ProviderMessageID, &item.Kind, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PendingEmailFeedback{}, false, nil
	}
	if err != nil {
		return domain.PendingEmailFeedback{}, false, err
	}
	return item, true, nil
}

func (s *Store) ListPendingEmailFeedback(ctx context.Context, afterProviderMessageID string, limit int) ([]domain.PendingEmailFeedback, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT provider_message_id, kind, created_at FROM email_feedback_pending
		WHERE provider_message_id > $1
		ORDER BY provider_message_id LIMIT $2`, afterProviderMessageID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.PendingEmailFeedback, 0)
	for rows.Next() {
		var item domain.PendingEmailFeedback
		if err := rows.Scan(&item.ProviderMessageID, &item.Kind, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) DeletePendingEmailFeedback(ctx context.Context, providerMessageID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM email_feedback_pending WHERE provider_message_id=$1`, providerMessageID)
	return err
}
