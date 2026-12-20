package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// SupportStore returns the Postgres support/audit store (the Store itself).
func (s *Store) SupportStore() ports.SupportStore { return s }

var _ ports.SupportStore = (*Store)(nil)

func (s *Store) GetSupportOperator(ctx context.Context, userID domain.UserID) (domain.SupportOperator, error) {
	var op domain.SupportOperator
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, role, status, created_at, created_by, revoked_at, revoked_by
		FROM support_operators WHERE user_id=$1`, string(userID),
	).Scan(&op.UserID, &op.Role, &op.Status, &op.CreatedAt, &op.CreatedBy, &op.RevokedAt, &op.RevokedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SupportOperator{}, ports.ErrNotFound
	}
	return op, err
}

func (s *Store) UpsertSupportOperator(ctx context.Context, operator domain.SupportOperator) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO support_operators (user_id, role, status, created_at, created_by, revoked_at, revoked_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (user_id) DO UPDATE SET role=EXCLUDED.role, status=EXCLUDED.status,
			created_at=EXCLUDED.created_at, created_by=EXCLUDED.created_by,
			revoked_at=EXCLUDED.revoked_at, revoked_by=EXCLUDED.revoked_by`,
		string(operator.UserID), operator.Role, operator.Status, operator.CreatedAt.UTC(),
		operator.CreatedBy, operator.RevokedAt, operator.RevokedBy)
	return err
}

func (s *Store) ListSupportOperators(ctx context.Context) ([]domain.SupportOperator, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT user_id, role, status, created_at, created_by, revoked_at, revoked_by
		FROM support_operators ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.SupportOperator, 0)
	for rows.Next() {
		var op domain.SupportOperator
		if err := rows.Scan(&op.UserID, &op.Role, &op.Status, &op.CreatedAt, &op.CreatedBy, &op.RevokedAt, &op.RevokedBy); err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *Store) CreateSupportGrant(ctx context.Context, grant domain.SupportGrant) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO support_access_grants
			(id, operator_user_id, subject_type, subject_id, scope, ticket_ref, reason,
			 created_by_user_id, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		grant.ID, string(grant.OperatorUserID), grant.SubjectType, grant.SubjectID, grant.Scope,
		grant.TicketRef, grant.Reason, string(grant.CreatedByUserID), grant.CreatedAt.UTC(), grant.ExpiresAt.UTC())
	return err
}

func (s *Store) GetSupportGrant(ctx context.Context, id string) (domain.SupportGrant, error) {
	var grant domain.SupportGrant
	err := s.pool.QueryRow(ctx, `
		SELECT id, operator_user_id, subject_type, subject_id, scope, ticket_ref, reason,
		       created_by_user_id, created_at, expires_at, revoked_at, revoked_by
		FROM support_access_grants WHERE id=$1`, id,
	).Scan(&grant.ID, &grant.OperatorUserID, &grant.SubjectType, &grant.SubjectID, &grant.Scope,
		&grant.TicketRef, &grant.Reason, &grant.CreatedByUserID, &grant.CreatedAt,
		&grant.ExpiresAt, &grant.RevokedAt, &grant.RevokedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SupportGrant{}, ports.ErrNotFound
	}
	return grant, err
}

func (s *Store) RevokeSupportGrant(ctx context.Context, id, revokedBy string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE support_access_grants SET revoked_at=$2, revoked_by=$3
		WHERE id=$1 AND revoked_at IS NULL`, id, at.UTC(), revokedBy)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetSupportGrant(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func scanSupportGrants(rows pgx.Rows) ([]domain.SupportGrant, error) {
	defer rows.Close()
	out := make([]domain.SupportGrant, 0)
	for rows.Next() {
		var grant domain.SupportGrant
		if err := rows.Scan(&grant.ID, &grant.OperatorUserID, &grant.SubjectType, &grant.SubjectID,
			&grant.Scope, &grant.TicketRef, &grant.Reason, &grant.CreatedByUserID,
			&grant.CreatedAt, &grant.ExpiresAt, &grant.RevokedAt, &grant.RevokedBy); err != nil {
			return nil, err
		}
		out = append(out, grant)
	}
	return out, rows.Err()
}

const supportGrantColumns = `id, operator_user_id, subject_type, subject_id, scope, ticket_ref, reason,
	created_by_user_id, created_at, expires_at, revoked_at, revoked_by`

func (s *Store) ListSupportGrantsForOperator(ctx context.Context, operatorID domain.UserID) ([]domain.SupportGrant, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+supportGrantColumns+`
		FROM support_access_grants WHERE operator_user_id=$1
		ORDER BY created_at DESC, id DESC`, string(operatorID))
	if err != nil {
		return nil, err
	}
	return scanSupportGrants(rows)
}

func (s *Store) ListSupportGrants(ctx context.Context) ([]domain.SupportGrant, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+supportGrantColumns+`
		FROM support_access_grants ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	return scanSupportGrants(rows)
}

func (s *Store) FindActiveSupportGrant(ctx context.Context, operatorID domain.UserID, subjectType, subjectID string, scopes []string, now time.Time) (domain.SupportGrant, bool, error) {
	var grant domain.SupportGrant
	err := s.pool.QueryRow(ctx, `SELECT `+supportGrantColumns+`
		FROM support_access_grants
		WHERE operator_user_id=$1 AND subject_type=$2 AND subject_id=$3
		  AND scope = ANY($4::text[]) AND revoked_at IS NULL AND expires_at > $5
		ORDER BY expires_at DESC, id DESC LIMIT 1`,
		string(operatorID), subjectType, subjectID, scopes, now.UTC(),
	).Scan(&grant.ID, &grant.OperatorUserID, &grant.SubjectType, &grant.SubjectID, &grant.Scope,
		&grant.TicketRef, &grant.Reason, &grant.CreatedByUserID, &grant.CreatedAt,
		&grant.ExpiresAt, &grant.RevokedAt, &grant.RevokedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SupportGrant{}, false, nil
	}
	if err != nil {
		return domain.SupportGrant{}, false, err
	}
	return grant, true, nil
}

func (s *Store) ResolveSupportSubjectOwner(ctx context.Context, subjectType, subjectID string) (domain.UserID, error) {
	var userID domain.UserID
	var err error
	switch subjectType {
	case domain.SupportSubjectCallRequest:
		err = s.pool.QueryRow(ctx, `SELECT user_id FROM call_requests WHERE id=$1`, subjectID).Scan(&userID)
	case domain.SupportSubjectPurchase:
		err = s.pool.QueryRow(ctx, `SELECT user_id FROM purchases WHERE id=$1`, subjectID).Scan(&userID)
	case domain.SupportSubjectCreditLot:
		err = s.pool.QueryRow(ctx, `SELECT user_id FROM credit_lots WHERE id=$1`, subjectID).Scan(&userID)
	case domain.SupportSubjectSupportRequest:
		// The request row may have been deleted after approval; the retained append-only
		// event history keeps the durable request_id -> user_id owner mapping for audit.
		err = s.pool.QueryRow(ctx, `SELECT user_id FROM (
			SELECT user_id FROM support_requests WHERE id=$1
			UNION ALL
			SELECT user_id FROM support_request_events WHERE request_id=$1
		) owners LIMIT 1`, subjectID).Scan(&userID)
	default:
		return "", ports.ErrNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ports.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return userID, nil
}

const supportRequestColumns = `id, user_id, receipt_reference, category, message, source,
	source_evidence, status, idempotency_key, created_at, updated_at, closed_at,
	last_actor, last_reason_code`

func scanSupportRequest(row pgx.Row) (domain.SupportRequest, error) {
	var req domain.SupportRequest
	err := row.Scan(&req.ID, &req.UserID, &req.ReceiptReference, &req.Category, &req.Message,
		&req.Source, &req.SourceEvidence, &req.Status, &req.IdempotencyKey,
		&req.CreatedAt, &req.UpdatedAt, &req.ClosedAt, &req.LastActor, &req.LastReasonCode)
	return req, err
}

type operatorAuditExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

func insertOperatorAudit(ctx context.Context, exec operatorAuditExecer, event domain.OperatorAuditEvent) error {
	metadata := "{}"
	if len(event.Metadata) > 0 {
		data, err := json.Marshal(event.Metadata)
		if err != nil {
			return fmt.Errorf("postgres support: encode audit metadata: %w", err)
		}
		metadata = string(data)
	}
	_, err := exec.Exec(ctx, `
		INSERT INTO operator_audit_events
			(id, occurred_at, actor_kind, actor_user_id, actor_role, action, subject_type, subject_id,
			 grant_id, request_id, outcome, reason_code, metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb)`,
		event.ID, event.OccurredAt.UTC(), event.ActorKind, string(event.ActorUserID), event.ActorRole,
		event.Action, event.SubjectType, event.SubjectID, event.GrantID, event.RequestID,
		event.Outcome, event.ReasonCode, metadata)
	return err
}

func (s *Store) CreateSupportRequest(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent) (domain.SupportRequest, bool, error) {
	return s.createSupportRequest(ctx, request, event, nil)
}

func (s *Store) CreateSupportRequestWithAudit(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) (domain.SupportRequest, bool, error) {
	return s.createSupportRequest(ctx, request, event, &audit)
}

func (s *Store) createSupportRequest(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent, audit *domain.OperatorAuditEvent) (domain.SupportRequest, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.SupportRequest{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx, `
		INSERT INTO support_requests
			(id, user_id, receipt_reference, category, message, source, source_evidence,
			 status, idempotency_key, created_at, updated_at, closed_at, last_actor, last_reason_code)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING
		RETURNING id`,
		request.ID, string(request.UserID), request.ReceiptReference, request.Category,
		request.Message, request.Source, request.SourceEvidence, request.Status,
		request.IdempotencyKey, request.CreatedAt.UTC(), request.UpdatedAt.UTC(),
		request.ClosedAt, request.LastActor, request.LastReasonCode,
	).Scan(&request.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		existing, err := scanSupportRequest(tx.QueryRow(ctx, `SELECT `+supportRequestColumns+`
			FROM support_requests WHERE user_id=$1 AND idempotency_key=$2`,
			string(request.UserID), request.IdempotencyKey))
		if err != nil {
			return domain.SupportRequest{}, false, err
		}
		if audit != nil {
			audit.SubjectID = existing.ID
			if err := insertOperatorAudit(ctx, tx, *audit); err != nil {
				return domain.SupportRequest{}, false, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.SupportRequest{}, false, err
		}
		return existing, true, nil
	}
	if err != nil {
		return domain.SupportRequest{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO support_request_events
			(id, request_id, user_id, actor, actor_kind, action, reason_code, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		event.ID, event.RequestID, string(event.UserID), event.Actor, event.ActorKind,
		event.Action, event.ReasonCode, event.CreatedAt.UTC()); err != nil {
		return domain.SupportRequest{}, false, err
	}
	if audit != nil {
		audit.SubjectID = request.ID
		if err := insertOperatorAudit(ctx, tx, *audit); err != nil {
			return domain.SupportRequest{}, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.SupportRequest{}, false, err
	}
	return request, false, nil
}
func (s *Store) ListSupportRequestsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequest, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT `+supportRequestColumns+`
		FROM support_requests WHERE user_id=$1
		ORDER BY created_at DESC, id DESC LIMIT $2`, string(userID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.SupportRequest, 0)
	for rows.Next() {
		req, err := scanSupportRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (s *Store) ListSupportRequestMetadata(ctx context.Context, limit int, cursor string) ([]domain.SupportRequestMetadata, string, error) {
	if limit <= 0 {
		limit = 50
	}
	args := []any{limit + 1}
	where := ""
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		args = append([]any{time.Unix(0, nanos).UTC(), cursor[i+1:]}, args...)
		where = "WHERE (created_at, id) < ($1,$2)"
	}
	query := `SELECT id, user_id, receipt_reference, category, status, source,
		(message <> '') AS has_message, created_at, updated_at, closed_at, last_reason_code
		FROM support_requests ` + where + `
		ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]domain.SupportRequestMetadata, 0)
	for rows.Next() {
		var meta domain.SupportRequestMetadata
		if err := rows.Scan(&meta.ID, &meta.UserID, &meta.ReceiptReference, &meta.Category,
			&meta.Status, &meta.Source, &meta.HasMessage, &meta.CreatedAt, &meta.UpdatedAt,
			&meta.ClosedAt, &meta.LastReasonCode); err != nil {
			return nil, "", err
		}
		out = append(out, meta)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = fmt.Sprintf("%d:%s", last.CreatedAt.UnixNano(), last.ID)
	}
	return out, next, nil
}

func (s *Store) GetSupportRequestMetadata(ctx context.Context, id string) (domain.SupportRequestMetadata, error) {
	var meta domain.SupportRequestMetadata
	err := s.pool.QueryRow(ctx, `SELECT id, user_id, receipt_reference, category, status, source,
		(message <> '') AS has_message, created_at, updated_at, closed_at, last_reason_code
		FROM support_requests WHERE id=$1`, id).Scan(&meta.ID, &meta.UserID,
		&meta.ReceiptReference, &meta.Category, &meta.Status, &meta.Source, &meta.HasMessage,
		&meta.CreatedAt, &meta.UpdatedAt, &meta.ClosedAt, &meta.LastReasonCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SupportRequestMetadata{}, ports.ErrNotFound
	}
	return meta, err
}

func (s *Store) GetSupportRequestMessage(ctx context.Context, id string) (string, error) {
	var message string
	err := s.pool.QueryRow(ctx, `SELECT message FROM support_requests WHERE id=$1`, id).Scan(&message)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ports.ErrNotFound
	}
	return message, err
}

func (s *Store) TransitionSupportRequest(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent) error {
	return s.transitionSupportRequest(ctx, id, fromStatuses, toStatus, reasonCode, actor, at, closedAt, event, nil)
}

func (s *Store) TransitionSupportRequestWithAudit(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) error {
	return s.transitionSupportRequest(ctx, id, fromStatuses, toStatus, reasonCode, actor, at, closedAt, event, &audit)
}

func (s *Store) transitionSupportRequest(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent, audit *domain.OperatorAuditEvent) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE support_requests
		SET status=$2, updated_at=$3, closed_at=$4, last_actor=$5, last_reason_code=$6
		WHERE id=$1 AND status = ANY($7::text[])`,
		id, toStatus, at.UTC(), closedAt, actor, reasonCode, fromStatuses)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM support_requests WHERE id=$1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ports.ErrNotFound
		}
		return ports.ErrConflict
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO support_request_events
			(id, request_id, user_id, actor, actor_kind, action, reason_code, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		event.ID, event.RequestID, string(event.UserID), event.Actor, event.ActorKind,
		event.Action, event.ReasonCode, event.CreatedAt.UTC()); err != nil {
		return err
	}
	if audit != nil {
		audit.SubjectID = id
		if err := insertOperatorAudit(ctx, tx, *audit); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListSupportRequestEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequestEvent, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, request_id, user_id, actor, actor_kind, action, reason_code, created_at
		FROM support_request_events WHERE user_id=$1
		ORDER BY created_at DESC, id DESC LIMIT $2`, string(userID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.SupportRequestEvent, 0)
	for rows.Next() {
		var event domain.SupportRequestEvent
		if err := rows.Scan(&event.ID, &event.RequestID, &event.UserID, &event.Actor,
			&event.ActorKind, &event.Action, &event.ReasonCode, &event.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}
func (s *Store) AppendOperatorAudit(ctx context.Context, event domain.OperatorAuditEvent) error {
	return insertOperatorAudit(ctx, s.pool, event)
}

// ListOperatorAuditForUser returns content-free audit rows whose subject is owned by
// the user, for the owner data export.
func (s *Store) ListOperatorAuditForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.OperatorAuditEvent, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, occurred_at, actor_kind, actor_user_id, actor_role, action,
		       subject_type, subject_id, grant_id, request_id, outcome, reason_code, metadata
		FROM operator_audit_events e
		WHERE (e.subject_type = 'call_request' AND e.subject_id IN (
		          SELECT id FROM call_requests WHERE user_id = $1))
		   OR (e.subject_type = 'purchase' AND e.subject_id IN (
		          SELECT id FROM purchases WHERE user_id = $1))
		   OR (e.subject_type = 'credit_lot' AND e.subject_id IN (
		          SELECT id FROM credit_lots WHERE user_id = $1))
		   OR (e.subject_type = 'support_request' AND (
		          e.subject_id IN (SELECT id FROM support_requests WHERE user_id = $1)
		          OR e.subject_id IN (SELECT request_id FROM support_request_events WHERE user_id = $1)))
		ORDER BY e.occurred_at DESC, e.id DESC LIMIT $2`, string(userID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.OperatorAuditEvent, 0)
	for rows.Next() {
		var event domain.OperatorAuditEvent
		var metadata []byte
		if err := rows.Scan(&event.ID, &event.OccurredAt, &event.ActorKind, &event.ActorUserID,
			&event.ActorRole, &event.Action, &event.SubjectType, &event.SubjectID,
			&event.GrantID, &event.RequestID, &event.Outcome, &event.ReasonCode, &metadata); err != nil {
			return nil, err
		}
		if len(metadata) > 0 {
			if err := json.Unmarshal(metadata, &event.Metadata); err != nil {
				return nil, err
			}
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

func (s *Store) ListOperatorAudit(ctx context.Context, limit int, cursor string) ([]domain.OperatorAuditEvent, string, error) {
	args := []any{limit + 1}
	where := ""
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		args = append([]any{time.Unix(0, nanos).UTC(), cursor[i+1:]}, args...)
		where = "WHERE (occurred_at, id) < ($1,$2)"
	}
	query := `SELECT id, occurred_at, actor_kind, actor_user_id, actor_role, action,
		subject_type, subject_id, grant_id, request_id, outcome, reason_code, metadata
		FROM operator_audit_events ` + where + `
		ORDER BY occurred_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]domain.OperatorAuditEvent, 0)
	for rows.Next() {
		var event domain.OperatorAuditEvent
		var metadata []byte
		if err := rows.Scan(&event.ID, &event.OccurredAt, &event.ActorKind, &event.ActorUserID,
			&event.ActorRole, &event.Action, &event.SubjectType, &event.SubjectID,
			&event.GrantID, &event.RequestID, &event.Outcome, &event.ReasonCode, &metadata); err != nil {
			return nil, "", err
		}
		if len(metadata) > 0 {
			if err := json.Unmarshal(metadata, &event.Metadata); err != nil {
				return nil, "", err
			}
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = fmt.Sprintf("%d:%s", last.OccurredAt.UnixNano(), last.ID)
	}
	return out, next, nil
}
