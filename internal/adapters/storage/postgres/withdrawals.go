package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const withdrawalColumns = `id, user_id, purchase_id, receipt_reference, source, source_evidence,
	status, idempotency_key, policy_version, terms_version, calculation_version, currency,
	granted_credits, unused_credits, consumed_credits, expired_credits, captured_gross_minor,
	prior_refunded_minor, refund_amount_minor, requested_at, approved_at, closed_at,
	last_actor, last_reason, created_at, updated_at`

const withdrawalEventColumns = `id, request_id, user_id, actor, actor_kind, action, reason, idempotency_key, created_at`

const providerRefundColumns = `id, withdrawal_request_id, purchase_id, user_id, provider,
	provider_refund_id, amount_minor, currency, status, provider_created_at, created_at, updated_at`

const refundAttemptColumns = `id, withdrawal_request_id, purchase_id, user_id, attempt_number,
	provider_idempotency_key, operator_idempotency_key, state, provider_refund_id, actor, reason, created_at, updated_at`

func scanWithdrawal(row creditRowScanner) (domain.WithdrawalRequest, error) {
	var (
		r                                    domain.WithdrawalRequest
		id, uid, purchaseID, receiptRef      string
		source, evidence, status, idem       string
		policyVersion, termsVersion, calcVer string
		currency, lastActor, lastReason      string
		approvedAt, closedAt                 sql.NullTime
	)
	if err := row.Scan(&id, &uid, &purchaseID, &receiptRef, &source, &evidence,
		&status, &idem, &policyVersion, &termsVersion, &calcVer, &currency,
		&r.GrantedCredits, &r.UnusedCredits, &r.ConsumedCredits, &r.ExpiredCredits,
		&r.CapturedGrossMinor, &r.PriorRefundedMinor, &r.RefundAmountMinor,
		&r.RequestedAt, &approvedAt, &closedAt, &lastActor, &lastReason, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return domain.WithdrawalRequest{}, err
	}
	r.ID = domain.WithdrawalRequestID(id)
	r.UserID = domain.UserID(uid)
	r.PurchaseID = domain.PurchaseID(purchaseID)
	r.ReceiptReference = receiptRef
	r.Source = domain.WithdrawalSource(source)
	r.SourceEvidence = evidence
	r.Status = domain.WithdrawalStatus(status)
	r.IdempotencyKey = idem
	r.PolicyVersion = policyVersion
	r.TermsVersion = termsVersion
	r.CalculationVersion = calcVer
	r.Currency = currency
	r.LastActor = lastActor
	r.LastReason = lastReason
	if approvedAt.Valid {
		t := approvedAt.Time.UTC()
		r.ApprovedAt = &t
	}
	if closedAt.Valid {
		t := closedAt.Time.UTC()
		r.ClosedAt = &t
	}
	r.RequestedAt = r.RequestedAt.UTC()
	r.CreatedAt = r.CreatedAt.UTC()
	r.UpdatedAt = r.UpdatedAt.UTC()
	return r, nil
}

func scanWithdrawalEvent(row creditRowScanner) (domain.WithdrawalRequestEvent, error) {
	var (
		e                     domain.WithdrawalRequestEvent
		id, requestID, userID string
	)
	if err := row.Scan(&id, &requestID, &userID, &e.Actor, &e.ActorKind, &e.Action, &e.Reason, &e.IdempotencyKey, &e.CreatedAt); err != nil {
		return domain.WithdrawalRequestEvent{}, err
	}
	e.ID = domain.WithdrawalRequestEventID(id)
	e.RequestID = domain.WithdrawalRequestID(requestID)
	e.UserID = domain.UserID(userID)
	e.CreatedAt = e.CreatedAt.UTC()
	return e, nil
}

func scanProviderRefund(row creditRowScanner) (domain.ProviderRefundRecord, error) {
	var (
		r                                                        domain.ProviderRefundRecord
		id, requestID, purchaseID, uid, provider, providerRefund string
		currency, status                                         string
		providerCreated                                          sql.NullTime
	)
	if err := row.Scan(&id, &requestID, &purchaseID, &uid, &provider, &providerRefund,
		&r.AmountMinor, &currency, &status, &providerCreated, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return domain.ProviderRefundRecord{}, err
	}
	r.ID = domain.ProviderRefundRecordID(id)
	r.RequestID = domain.WithdrawalRequestID(requestID)
	r.PurchaseID = domain.PurchaseID(purchaseID)
	r.UserID = domain.UserID(uid)
	r.Provider = provider
	r.ProviderRefundID = providerRefund
	r.Currency = currency
	r.Status = status
	if providerCreated.Valid {
		t := providerCreated.Time.UTC()
		r.ProviderCreatedAt = &t
	}
	r.CreatedAt = r.CreatedAt.UTC()
	r.UpdatedAt = r.UpdatedAt.UTC()
	return r, nil
}

func scanRefundAttempt(row creditRowScanner) (domain.WithdrawalRefundAttempt, error) {
	var (
		a                            domain.WithdrawalRefundAttempt
		id, requestID, purchase      string
		uid, key, operatorKey, state string
	)
	if err := row.Scan(&id, &requestID, &purchase, &uid, &a.AttemptNumber, &key, &operatorKey,
		&state, &a.ProviderRefundID, &a.Actor, &a.Reason, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return domain.WithdrawalRefundAttempt{}, err
	}
	a.ID = domain.WithdrawalRefundAttemptID(id)
	a.RequestID = domain.WithdrawalRequestID(requestID)
	a.PurchaseID = domain.PurchaseID(purchase)
	a.UserID = domain.UserID(uid)
	a.ProviderIdempotencyKey = key
	a.OperatorIdempotencyKey = operatorKey
	a.State = domain.WithdrawalRefundAttemptState(state)
	a.CreatedAt = a.CreatedAt.UTC()
	a.UpdatedAt = a.UpdatedAt.UTC()
	return a, nil
}

func (s *Store) GetWithdrawalRequest(ctx context.Context, userID domain.UserID, id domain.WithdrawalRequestID) (domain.WithdrawalRequest, error) {
	r, err := scanWithdrawal(s.pool.QueryRow(ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests WHERE id = $1 AND user_id = $2`,
		string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WithdrawalRequest{}, fmt.Errorf("postgres: withdrawal %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.WithdrawalRequest{}, fmt.Errorf("postgres: get withdrawal: %w", err)
	}
	return r, nil
}

func (s *Store) ListWithdrawalRequests(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequest, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list withdrawals: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRequest, 0)
	for rows.Next() {
		r, err := scanWithdrawal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListAllWithdrawalRequests(ctx context.Context) ([]domain.WithdrawalRequest, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all withdrawals: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRequest, 0)
	for rows.Next() {
		r, err := scanWithdrawal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListWithdrawalEvents(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRequestEvent, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+withdrawalEventColumns+` FROM withdrawal_request_events WHERE user_id = $1 ORDER BY created_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list withdrawal events: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRequestEvent, 0)
	for rows.Next() {
		e, err := scanWithdrawalEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) ListProviderRefundRecords(ctx context.Context, userID domain.UserID) ([]domain.ProviderRefundRecord, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+providerRefundColumns+` FROM provider_refund_records WHERE user_id = $1 ORDER BY created_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list provider refunds: %w", err)
	}
	defer rows.Close()
	out := make([]domain.ProviderRefundRecord, 0)
	for rows.Next() {
		r, err := scanProviderRefund(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListAllProviderRefundRecords(ctx context.Context) ([]domain.ProviderRefundRecord, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+providerRefundColumns+` FROM provider_refund_records ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all provider refunds: %w", err)
	}
	defer rows.Close()
	out := make([]domain.ProviderRefundRecord, 0)
	for rows.Next() {
		r, err := scanProviderRefund(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListWithdrawalRefundAttempts(ctx context.Context, userID domain.UserID) ([]domain.WithdrawalRefundAttempt, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+refundAttemptColumns+` FROM withdrawal_refund_attempts WHERE user_id = $1 ORDER BY created_at, withdrawal_request_id, attempt_number, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list refund attempts: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRefundAttempt, 0)
	for rows.Next() {
		a, err := scanRefundAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListAllWithdrawalRefundAttempts(ctx context.Context) ([]domain.WithdrawalRefundAttempt, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+refundAttemptColumns+` FROM withdrawal_refund_attempts ORDER BY created_at, withdrawal_request_id, attempt_number, id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all refund attempts: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRefundAttempt, 0)
	for rows.Next() {
		a, err := scanRefundAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) GetWithdrawalRequest(id domain.WithdrawalRequestID) (domain.WithdrawalRequest, error) {
	r, err := scanWithdrawal(t.tx.QueryRow(t.ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests WHERE id = $1 AND user_id = $2`,
		string(id), string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WithdrawalRequest{}, fmt.Errorf("postgres: withdrawal %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.WithdrawalRequest{}, fmt.Errorf("postgres: get withdrawal: %w", err)
	}
	return r, nil
}

func (t *postgresCreditTx) FindWithdrawalRequestByIdempotencyKey(userID domain.UserID, key string) (domain.WithdrawalRequest, bool, error) {
	r, err := scanWithdrawal(t.tx.QueryRow(t.ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests WHERE user_id = $1 AND idempotency_key = $2`,
		string(userID), key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WithdrawalRequest{}, false, nil
	}
	if err != nil {
		return domain.WithdrawalRequest{}, false, fmt.Errorf("postgres: find withdrawal by idempotency: %w", err)
	}
	return r, true, nil
}

func (t *postgresCreditTx) ListWithdrawalRequests(userID domain.UserID) ([]domain.WithdrawalRequest, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+withdrawalColumns+` FROM withdrawal_requests WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list withdrawals: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRequest, 0)
	for rows.Next() {
		r, err := scanWithdrawal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) ListWithdrawalEvents(userID domain.UserID) ([]domain.WithdrawalRequestEvent, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+withdrawalEventColumns+` FROM withdrawal_request_events WHERE user_id = $1 ORDER BY created_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list withdrawal events: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRequestEvent, 0)
	for rows.Next() {
		e, err := scanWithdrawalEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) InsertWithdrawalRequest(r domain.WithdrawalRequest) error {
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO withdrawal_requests (`+withdrawalColumns+`) VALUES
		($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)`,
		string(r.ID), string(r.UserID), string(r.PurchaseID), r.ReceiptReference, string(r.Source),
		r.SourceEvidence, string(r.Status), r.IdempotencyKey, r.PolicyVersion, r.TermsVersion,
		r.CalculationVersion, r.Currency, r.GrantedCredits, r.UnusedCredits, r.ConsumedCredits,
		r.ExpiredCredits, r.CapturedGrossMinor, r.PriorRefundedMinor, r.RefundAmountMinor,
		r.RequestedAt, r.ApprovedAt, r.ClosedAt, r.LastActor, r.LastReason, r.CreatedAt, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert withdrawal: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) UpdateWithdrawalRequest(r domain.WithdrawalRequest) error {
	tag, err := t.tx.Exec(t.ctx,
		`UPDATE withdrawal_requests SET receipt_reference=$3, source=$4, source_evidence=$5,
			status=$6, idempotency_key=$7, policy_version=$8, terms_version=$9, calculation_version=$10,
			currency=$11, granted_credits=$12, unused_credits=$13, consumed_credits=$14,
			expired_credits=$15, captured_gross_minor=$16, prior_refunded_minor=$17,
			refund_amount_minor=$18, requested_at=$19, approved_at=$20, closed_at=$21,
			last_actor=$22, last_reason=$23, updated_at=$24
			WHERE id=$1 AND user_id=$2`,
		string(r.ID), string(r.UserID), r.ReceiptReference, string(r.Source), r.SourceEvidence,
		string(r.Status), r.IdempotencyKey, r.PolicyVersion, r.TermsVersion, r.CalculationVersion,
		r.Currency, r.GrantedCredits, r.UnusedCredits, r.ConsumedCredits, r.ExpiredCredits,
		r.CapturedGrossMinor, r.PriorRefundedMinor, r.RefundAmountMinor, r.RequestedAt,
		r.ApprovedAt, r.ClosedAt, r.LastActor, r.LastReason, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: update withdrawal: %w", mapCreditConflict(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: withdrawal %s: %w", r.ID, ports.ErrNotFound)
	}
	return nil
}

func (t *postgresCreditTx) FindWithdrawalEventByIdempotencyKey(key string) (domain.WithdrawalRequestEvent, bool, error) {
	if key == "" {
		return domain.WithdrawalRequestEvent{}, false, nil
	}
	e, err := scanWithdrawalEvent(t.tx.QueryRow(t.ctx,
		`SELECT `+withdrawalEventColumns+` FROM withdrawal_request_events WHERE idempotency_key = $1`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WithdrawalRequestEvent{}, false, nil
	}
	if err != nil {
		return domain.WithdrawalRequestEvent{}, false, fmt.Errorf("postgres: find withdrawal event by idempotency: %w", err)
	}
	return e, true, nil
}

func (t *postgresCreditTx) InsertWithdrawalRequestEvent(e domain.WithdrawalRequestEvent) error {
	if e.UserID != t.userID {
		return fmt.Errorf("postgres: withdrawal event: %w", ports.ErrInvalidInput)
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO withdrawal_request_events (`+withdrawalEventColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		string(e.ID), string(e.RequestID), string(e.UserID), e.Actor, e.ActorKind, e.Action, e.Reason, e.IdempotencyKey, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert withdrawal event: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) ListProviderRefundRecords(userID domain.UserID) ([]domain.ProviderRefundRecord, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+providerRefundColumns+` FROM provider_refund_records WHERE user_id = $1 ORDER BY created_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list provider refunds: %w", err)
	}
	defer rows.Close()
	out := make([]domain.ProviderRefundRecord, 0)
	for rows.Next() {
		r, err := scanProviderRefund(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) FindProviderRefundByProviderID(providerRefundID string) (domain.ProviderRefundRecord, bool, error) {
	r, err := scanProviderRefund(t.tx.QueryRow(t.ctx,
		`SELECT `+providerRefundColumns+` FROM provider_refund_records WHERE provider_refund_id = $1`,
		providerRefundID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ProviderRefundRecord{}, false, nil
	}
	if err != nil {
		return domain.ProviderRefundRecord{}, false, fmt.Errorf("postgres: find provider refund: %w", err)
	}
	return r, true, nil
}

func (t *postgresCreditTx) InsertProviderRefundRecord(r domain.ProviderRefundRecord) error {
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO provider_refund_records (`+providerRefundColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		string(r.ID), string(r.RequestID), string(r.PurchaseID), string(r.UserID), r.Provider,
		r.ProviderRefundID, r.AmountMinor, r.Currency, r.Status, r.ProviderCreatedAt, r.CreatedAt, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert provider refund: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) UpdateProviderRefundRecord(r domain.ProviderRefundRecord) error {
	tag, err := t.tx.Exec(t.ctx,
		`UPDATE provider_refund_records SET status=$3, provider_created_at=$4, updated_at=$5
			WHERE id=$1 AND user_id=$2`,
		string(r.ID), string(r.UserID), r.Status, r.ProviderCreatedAt, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: update provider refund: %w", mapCreditConflict(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: provider refund %s: %w", r.ID, ports.ErrNotFound)
	}
	return nil
}

func (t *postgresCreditTx) ListWithdrawalRefundAttempts(userID domain.UserID) ([]domain.WithdrawalRefundAttempt, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+refundAttemptColumns+` FROM withdrawal_refund_attempts WHERE user_id = $1 ORDER BY created_at, withdrawal_request_id, attempt_number, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list refund attempts: %w", err)
	}
	defer rows.Close()
	out := make([]domain.WithdrawalRefundAttempt, 0)
	for rows.Next() {
		a, err := scanRefundAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) FindWithdrawalRefundAttemptByProviderKey(key string) (domain.WithdrawalRefundAttempt, bool, error) {
	a, err := scanRefundAttempt(t.tx.QueryRow(t.ctx,
		`SELECT `+refundAttemptColumns+` FROM withdrawal_refund_attempts WHERE provider_idempotency_key = $1`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WithdrawalRefundAttempt{}, false, nil
	}
	if err != nil {
		return domain.WithdrawalRefundAttempt{}, false, fmt.Errorf("postgres: find refund attempt: %w", err)
	}
	return a, true, nil
}

func (t *postgresCreditTx) InsertWithdrawalRefundAttempt(a domain.WithdrawalRefundAttempt) error {
	if a.UserID != t.userID {
		return fmt.Errorf("postgres: refund attempt: %w", ports.ErrInvalidInput)
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO withdrawal_refund_attempts (`+refundAttemptColumns+`) VALUES
		($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		string(a.ID), string(a.RequestID), string(a.PurchaseID), string(a.UserID),
		a.AttemptNumber, a.ProviderIdempotencyKey, a.OperatorIdempotencyKey, string(a.State),
		a.ProviderRefundID, a.Actor, a.Reason, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert refund attempt: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) UpdateWithdrawalRefundAttempt(a domain.WithdrawalRefundAttempt) error {
	tag, err := t.tx.Exec(t.ctx,
		`UPDATE withdrawal_refund_attempts SET state=$3, provider_refund_id=$4, reason=$5,
			updated_at=$6 WHERE id=$1 AND user_id=$2`,
		string(a.ID), string(a.UserID), string(a.State), a.ProviderRefundID, a.Reason, a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("postgres: update refund attempt: %w", mapCreditConflict(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: refund attempt %s: %w", a.ID, ports.ErrNotFound)
	}
	return nil
}
