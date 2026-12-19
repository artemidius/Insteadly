package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.CreditStore on Postgres. WithUserLock locks the owner row so
// all credit writes for a user serialize across processes.
var _ ports.CreditStore = (*Store)(nil)

const purchaseColumns = `id, user_id, offer_id, offer_version, market_id, market_timezone,
	credits, validity_months, price_minor, currency, tax_treatment, stripe_price_id,
	stripe_checkout_session_id, stripe_payment_intent_id, stripe_receipt_url,
	stripe_invoice_id, stripe_invoice_url, stripe_dispute_id, stripe_dispute_status, status,
	amount_subtotal_minor, amount_tax_minor, amount_total_minor, refunded_amount_minor,
	idempotency_key, paid_at, created_at, updated_at, mode`

const lotColumns = `id, user_id, purchase_id, source, offer_id, offer_version, market_id,
	market_timezone, credits_granted, expires_at, granted_by, grant_reason, created_at`

const ledgerColumns = `id, user_id, lot_id, purchase_id, reservation_id, request_id, call_id,
	kind, credits, actor, reason, idempotency_key, created_at`

const reservationColumns = `id, user_id, lot_id, request_id, call_id, credits, state,
	idempotency_key, reserved_at, consumed_at, released_at, release_reason`

const eventColumns = `event_id, type, purchase_id, outcome, processed_at`

type creditRowScanner interface {
	Scan(dest ...any) error
}

func mapCreditConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s", ports.ErrConflict, pgErr.ConstraintName)
	}
	return err
}

func scanPurchase(row creditRowScanner) (domain.Purchase, error) {
	var (
		p                                                        domain.Purchase
		id, uid, offer, offerVersion, market, timezone, currency string
		tax, mode                                                string
		stripePrice                                              string
		session, paymentIntent, receipt, invoice, invoiceURL     sql.NullString
		disputeID, disputeStatus                                 sql.NullString
		status                                                   string
		subtotal, taxAmount, total                               sql.NullInt64
		refunded                                                 int64
		idem                                                     string
		paidAt                                                   sql.NullTime
	)
	if err := row.Scan(&id, &uid, &offer, &offerVersion, &market, &timezone,
		&p.Credits, &p.ValidityMonths, &p.PriceMinor, &currency, &tax, &stripePrice,
		&session, &paymentIntent, &receipt, &invoice, &invoiceURL, &disputeID, &disputeStatus, &status,
		&subtotal, &taxAmount, &total, &refunded, &idem, &paidAt, &p.CreatedAt, &p.UpdatedAt, &mode); err != nil {
		return domain.Purchase{}, err
	}
	p.ID = domain.PurchaseID(id)
	p.UserID = domain.UserID(uid)
	p.OfferID = offer
	p.OfferVersion = offerVersion
	p.MarketID = market
	p.MarketTimezone = timezone
	p.Currency = currency
	p.TaxTreatment = domain.TaxTreatment(tax)
	p.StripePriceID = stripePrice
	p.StripeCheckoutSessionID = session.String
	p.StripePaymentIntentID = paymentIntent.String
	p.StripeReceiptURL = receipt.String
	p.StripeInvoiceID = invoice.String
	p.StripeInvoiceURL = invoiceURL.String
	p.StripeDisputeID = disputeID.String
	p.StripeDisputeStatus = disputeStatus.String
	p.Status = domain.PurchaseStatus(status)
	p.AmountSubtotalMinor = nullInt64Ptr(subtotal)
	p.AmountTaxMinor = nullInt64Ptr(taxAmount)
	p.AmountTotalMinor = nullInt64Ptr(total)
	p.RefundedAmountMinor = refunded
	p.IdempotencyKey = idem
	p.Mode = domain.PaymentMode(mode)
	if paidAt.Valid {
		t := paidAt.Time.UTC()
		p.PaidAt = &t
	}
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	return p, nil
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	value := v.Int64
	return &value
}

func scanLot(row creditRowScanner) (domain.CreditLot, error) {
	var (
		l                                             domain.CreditLot
		id, uid                                       string
		purchaseID                                    sql.NullString
		source, offer, offerVersion, market, timezone string
		grantedBy, reason                             string
	)
	if err := row.Scan(&id, &uid, &purchaseID, &source, &offer, &offerVersion, &market,
		&timezone, &l.CreditsGranted, &l.ExpiresAt, &grantedBy, &reason, &l.CreatedAt); err != nil {
		return domain.CreditLot{}, err
	}
	l.ID = domain.CreditLotID(id)
	l.UserID = domain.UserID(uid)
	if purchaseID.Valid {
		pid := domain.PurchaseID(purchaseID.String)
		l.PurchaseID = &pid
	}
	l.Source = domain.CreditLotSource(source)
	l.OfferID = offer
	l.OfferVersion = offerVersion
	l.MarketID = market
	l.MarketTimezone = timezone
	l.GrantedBy = grantedBy
	l.GrantReason = reason
	l.ExpiresAt = l.ExpiresAt.UTC()
	l.CreatedAt = l.CreatedAt.UTC()
	return l, nil
}

func scanLedger(row creditRowScanner) (domain.CreditLedgerEntry, error) {
	var (
		e                                            domain.CreditLedgerEntry
		id, uid, lotID                               string
		purchaseID, reservationID, requestID, callID sql.NullString
		kind                                         string
	)
	if err := row.Scan(&id, &uid, &lotID, &purchaseID, &reservationID, &requestID, &callID,
		&kind, &e.Credits, &e.Actor, &e.Reason, &e.IdempotencyKey, &e.CreatedAt); err != nil {
		return domain.CreditLedgerEntry{}, err
	}
	e.ID = domain.CreditLedgerEntryID(id)
	e.UserID = domain.UserID(uid)
	e.LotID = domain.CreditLotID(lotID)
	if purchaseID.Valid {
		v := domain.PurchaseID(purchaseID.String)
		e.PurchaseID = &v
	}
	if reservationID.Valid {
		v := domain.CreditReservationID(reservationID.String)
		e.ReservationID = &v
	}
	if requestID.Valid {
		v := domain.CallRequestID(requestID.String)
		e.RequestID = &v
	}
	if callID.Valid {
		v := domain.CallID(callID.String)
		e.CallID = &v
	}
	e.Kind = domain.CreditLedgerKind(kind)
	e.CreatedAt = e.CreatedAt.UTC()
	return e, nil
}

func scanReservation(row creditRowScanner) (domain.CreditReservation, error) {
	var (
		r                          domain.CreditReservation
		id, uid, lotID             string
		requestID                  sql.NullString
		callID                     sql.NullString
		state, idem, releaseReason string
		consumedAt, releasedAt     sql.NullTime
	)
	if err := row.Scan(&id, &uid, &lotID, &requestID, &callID, &r.Credits, &state, &idem,
		&r.ReservedAt, &consumedAt, &releasedAt, &releaseReason); err != nil {
		return domain.CreditReservation{}, err
	}
	r.ID = domain.CreditReservationID(id)
	r.UserID = domain.UserID(uid)
	r.LotID = domain.CreditLotID(lotID)
	if requestID.Valid {
		r.RequestID = domain.CallRequestID(requestID.String)
	}
	if callID.Valid {
		v := domain.CallID(callID.String)
		r.CallID = &v
	}
	r.State = state
	r.IdempotencyKey = idem
	if consumedAt.Valid {
		t := consumedAt.Time.UTC()
		r.ConsumedAt = &t
	}
	if releasedAt.Valid {
		t := releasedAt.Time.UTC()
		r.ReleasedAt = &t
	}
	r.ReleaseReason = releaseReason
	r.ReservedAt = r.ReservedAt.UTC()
	return r, nil
}

func scanEvent(row creditRowScanner) (domain.ProcessedStripeEvent, error) {
	var (
		e          domain.ProcessedStripeEvent
		purchaseID sql.NullString
	)
	if err := row.Scan(&e.EventID, &e.Type, &purchaseID, &e.Outcome, &e.ProcessedAt); err != nil {
		return domain.ProcessedStripeEvent{}, err
	}
	if purchaseID.Valid {
		v := domain.PurchaseID(purchaseID.String)
		e.PurchaseID = &v
	}
	e.ProcessedAt = e.ProcessedAt.UTC()
	return e, nil
}

func (s *Store) GetPurchase(ctx context.Context, userID domain.UserID, id domain.PurchaseID) (domain.Purchase, error) {
	p, err := scanPurchase(s.pool.QueryRow(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE id = $1 AND user_id = $2`,
		string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase: %w", err)
	}
	return p, nil
}

func (s *Store) GetPurchaseByID(ctx context.Context, id domain.PurchaseID) (domain.Purchase, error) {
	p, err := scanPurchase(s.pool.QueryRow(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE id = $1`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase: %w", err)
	}
	return p, nil
}

func (s *Store) GetPurchaseByIdempotencyKey(ctx context.Context, userID domain.UserID, key string) (domain.Purchase, error) {
	p, err := scanPurchase(s.pool.QueryRow(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE user_id = $1 AND idempotency_key = $2`,
		string(userID), key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase idempotency key: %w", ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase by idempotency: %w", err)
	}
	return p, nil
}

func (s *Store) GetPurchaseBySessionID(ctx context.Context, sessionID string) (domain.Purchase, error) {
	p, err := scanPurchase(s.pool.QueryRow(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE stripe_checkout_session_id = $1`, sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase session: %w", ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase by session: %w", err)
	}
	return p, nil
}

func (s *Store) GetPurchaseByPaymentIntentID(ctx context.Context, paymentIntentID string) (domain.Purchase, error) {
	p, err := scanPurchase(s.pool.QueryRow(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE stripe_payment_intent_id = $1`, paymentIntentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase payment intent: %w", ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase by payment intent: %w", err)
	}
	return p, nil
}

func (s *Store) ListPurchases(ctx context.Context, userID domain.UserID) ([]domain.Purchase, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list purchases: %w", err)
	}
	defer rows.Close()
	var out []domain.Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ListAllPurchases(ctx context.Context) ([]domain.Purchase, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+purchaseColumns+` FROM purchases ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all purchases: %w", err)
	}
	defer rows.Close()
	var out []domain.Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListAllLots returns every credit lot for the read-only operator report.
func (s *Store) ListAllLots(ctx context.Context) ([]domain.CreditLot, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+lotColumns+` FROM credit_lots ORDER BY expires_at, id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all lots: %w", err)
	}
	defer rows.Close()
	var out []domain.CreditLot
	for rows.Next() {
		lot, err := scanLot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, lot)
	}
	return out, rows.Err()
}

// ListAllLedger returns every ledger entry for the read-only operator report.
func (s *Store) ListAllLedger(ctx context.Context) ([]domain.CreditLedgerEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+ledgerColumns+` FROM credit_ledger_entries ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list all ledger: %w", err)
	}
	defer rows.Close()
	var out []domain.CreditLedgerEntry
	for rows.Next() {
		entry, err := scanLedger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Store) GetReservation(ctx context.Context, userID domain.UserID, id domain.CreditReservationID) (domain.CreditReservation, error) {
	r, err := scanReservation(s.pool.QueryRow(ctx,
		`SELECT `+reservationColumns+` FROM credit_reservations WHERE id = $1 AND user_id = $2`,
		string(id), string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditReservation{}, fmt.Errorf("postgres: reservation %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CreditReservation{}, fmt.Errorf("postgres: get reservation: %w", err)
	}
	return r, nil
}

func (s *Store) GetStripeEvent(ctx context.Context, eventID string) (domain.ProcessedStripeEvent, bool, error) {
	ev, err := scanEvent(s.pool.QueryRow(ctx,
		`SELECT `+eventColumns+` FROM processed_stripe_events WHERE event_id = $1`, eventID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ProcessedStripeEvent{}, false, nil
	}
	if err != nil {
		return domain.ProcessedStripeEvent{}, false, fmt.Errorf("postgres: get stripe event: %w", err)
	}
	return ev, true, nil
}

func (s *Store) ListUserIDsWithDueLots(ctx context.Context, now time.Time) ([]domain.UserID, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT DISTINCT user_id FROM credit_lots WHERE expires_at <= $1 ORDER BY user_id`, now)
	if err != nil {
		return nil, fmt.Errorf("postgres: due credit lots: %w", err)
	}
	defer rows.Close()
	var out []domain.UserID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, domain.UserID(id))
	}
	return out, rows.Err()
}

// WithUserLock begins a transaction and locks the owner row so all credit writes for the
// user serialize; the transaction commits only if fn returns nil.
func (s *Store) WithUserLock(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin credit tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, string(userID)).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("postgres: user %s: %w", userID, ports.ErrNotFound)
		}
		return fmt.Errorf("postgres: lock user: %w", err)
	}
	if err := fn(&postgresCreditTx{ctx: ctx, tx: tx, userID: userID}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit credit tx: %w", err)
	}
	return nil
}

type postgresCreditTx struct {
	ctx    context.Context
	tx     pgx.Tx
	userID domain.UserID
}

func (t *postgresCreditTx) GetPurchase(id domain.PurchaseID) (domain.Purchase, error) {
	p, err := scanPurchase(t.tx.QueryRow(t.ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE id = $1 AND user_id = $2`,
		string(id), string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, fmt.Errorf("postgres: purchase %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.Purchase{}, fmt.Errorf("postgres: get purchase: %w", err)
	}
	return p, nil
}

func (t *postgresCreditTx) FindPurchaseByIdempotencyKey(userID domain.UserID, key string) (domain.Purchase, bool, error) {
	p, err := scanPurchase(t.tx.QueryRow(t.ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE user_id = $1 AND idempotency_key = $2`,
		string(userID), key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, false, nil
	}
	if err != nil {
		return domain.Purchase{}, false, fmt.Errorf("postgres: find purchase by idempotency: %w", err)
	}
	return p, true, nil
}

func (t *postgresCreditTx) ListPurchases(userID domain.UserID) ([]domain.Purchase, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list purchases: %w", err)
	}
	defer rows.Close()
	var out []domain.Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) InsertPurchase(p domain.Purchase) error {
	if !p.Mode.Stamped() {
		return fmt.Errorf("postgres: insert purchase: %w", ports.ErrInvalidInput)
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO purchases (`+purchaseColumns+`) VALUES
		($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29)`,
		string(p.ID), string(p.UserID), p.OfferID, p.OfferVersion, p.MarketID, p.MarketTimezone,
		p.Credits, p.ValidityMonths, p.PriceMinor, p.Currency, string(p.TaxTreatment), p.StripePriceID,
		nullStringValue(p.StripeCheckoutSessionID), nullStringValue(p.StripePaymentIntentID),
		p.StripeReceiptURL, p.StripeInvoiceID, p.StripeInvoiceURL, p.StripeDisputeID, p.StripeDisputeStatus,
		string(p.Status), nullInt64(p.AmountSubtotalMinor), nullInt64(p.AmountTaxMinor),
		nullInt64(p.AmountTotalMinor), p.RefundedAmountMinor, p.IdempotencyKey,
		p.PaidAt, p.CreatedAt, p.UpdatedAt, string(p.Mode))
	if err != nil {
		return fmt.Errorf("postgres: insert purchase: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) UpdatePurchase(p domain.Purchase) error {
	tag, err := t.tx.Exec(t.ctx,
		`UPDATE purchases SET offer_id=$3, offer_version=$4, market_id=$5, market_timezone=$6,
			credits=$7, validity_months=$8, price_minor=$9, currency=$10, tax_treatment=$11,
			stripe_price_id=$12, stripe_checkout_session_id=$13, stripe_payment_intent_id=$14,
			stripe_receipt_url=$15, stripe_invoice_id=$16, stripe_dispute_id=$17,
			stripe_dispute_status=$18, status=$19, amount_subtotal_minor=$20, amount_tax_minor=$21,
			amount_total_minor=$22, refunded_amount_minor=$23, paid_at=$24, updated_at=$25,
			stripe_invoice_url=$26
			WHERE id=$1 AND user_id=$2`,
		string(p.ID), string(p.UserID), p.OfferID, p.OfferVersion, p.MarketID, p.MarketTimezone,
		p.Credits, p.ValidityMonths, p.PriceMinor, p.Currency, string(p.TaxTreatment), p.StripePriceID,
		nullStringValue(p.StripeCheckoutSessionID), nullStringValue(p.StripePaymentIntentID),
		p.StripeReceiptURL, p.StripeInvoiceID, p.StripeDisputeID, p.StripeDisputeStatus,
		string(p.Status), nullInt64(p.AmountSubtotalMinor), nullInt64(p.AmountTaxMinor),
		nullInt64(p.AmountTotalMinor), p.RefundedAmountMinor, p.PaidAt, p.UpdatedAt, p.StripeInvoiceURL)
	if err != nil {
		return fmt.Errorf("postgres: update purchase: %w", mapCreditConflict(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: purchase %s: %w", p.ID, ports.ErrNotFound)
	}
	return nil
}

func (t *postgresCreditTx) FindPurchaseBySessionID(sessionID string) (domain.Purchase, bool, error) {
	p, err := scanPurchase(t.tx.QueryRow(t.ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE stripe_checkout_session_id = $1 AND user_id = $2`,
		sessionID, string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, false, nil
	}
	if err != nil {
		return domain.Purchase{}, false, err
	}
	return p, true, nil
}

func (t *postgresCreditTx) FindPurchaseByPaymentIntentID(paymentIntentID string) (domain.Purchase, bool, error) {
	p, err := scanPurchase(t.tx.QueryRow(t.ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE stripe_payment_intent_id = $1 AND user_id = $2`,
		paymentIntentID, string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Purchase{}, false, nil
	}
	if err != nil {
		return domain.Purchase{}, false, err
	}
	return p, true, nil
}

func (t *postgresCreditTx) GetLot(id domain.CreditLotID) (domain.CreditLot, error) {
	lot, err := scanLot(t.tx.QueryRow(t.ctx,
		`SELECT `+lotColumns+` FROM credit_lots WHERE id = $1 AND user_id = $2`, string(id), string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditLot{}, fmt.Errorf("postgres: lot %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CreditLot{}, fmt.Errorf("postgres: get lot: %w", err)
	}
	return lot, nil
}

func (t *postgresCreditTx) FindLotByPurchaseID(purchaseID domain.PurchaseID) (domain.CreditLot, bool, error) {
	lot, err := scanLot(t.tx.QueryRow(t.ctx,
		`SELECT `+lotColumns+` FROM credit_lots WHERE purchase_id = $1 AND user_id = $2`,
		string(purchaseID), string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditLot{}, false, nil
	}
	if err != nil {
		return domain.CreditLot{}, false, err
	}
	return lot, true, nil
}

func (t *postgresCreditTx) ListLots(userID domain.UserID) ([]domain.CreditLot, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+lotColumns+` FROM credit_lots WHERE user_id = $1 ORDER BY expires_at, created_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list lots: %w", err)
	}
	defer rows.Close()
	var out []domain.CreditLot
	for rows.Next() {
		lot, err := scanLot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, lot)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) InsertLot(lot domain.CreditLot) error {
	var purchaseID *string
	if lot.PurchaseID != nil {
		v := string(*lot.PurchaseID)
		purchaseID = &v
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO credit_lots (`+lotColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		string(lot.ID), string(lot.UserID), purchaseID, string(lot.Source), lot.OfferID, lot.OfferVersion,
		lot.MarketID, lot.MarketTimezone, lot.CreditsGranted, lot.ExpiresAt, lot.GrantedBy,
		lot.GrantReason, lot.CreatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert lot: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) ListLedger(userID domain.UserID) ([]domain.CreditLedgerEntry, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+ledgerColumns+` FROM credit_ledger_entries WHERE user_id = $1 ORDER BY created_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list ledger: %w", err)
	}
	defer rows.Close()
	var out []domain.CreditLedgerEntry
	for rows.Next() {
		e, err := scanLedger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) FindLedgerByIdempotencyKey(key string) (domain.CreditLedgerEntry, bool, error) {
	e, err := scanLedger(t.tx.QueryRow(t.ctx,
		`SELECT `+ledgerColumns+` FROM credit_ledger_entries WHERE idempotency_key = $1`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditLedgerEntry{}, false, nil
	}
	if err != nil {
		return domain.CreditLedgerEntry{}, false, err
	}
	return e, true, nil
}

func (t *postgresCreditTx) InsertLedger(entry domain.CreditLedgerEntry) error {
	var purchaseID, reservationID, requestID, callID *string
	if entry.PurchaseID != nil {
		v := string(*entry.PurchaseID)
		purchaseID = &v
	}
	if entry.ReservationID != nil {
		v := string(*entry.ReservationID)
		reservationID = &v
	}
	if entry.RequestID != nil {
		v := string(*entry.RequestID)
		requestID = &v
	}
	if entry.CallID != nil {
		v := string(*entry.CallID)
		callID = &v
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO credit_ledger_entries (`+ledgerColumns+`) VALUES
		($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		string(entry.ID), string(entry.UserID), string(entry.LotID), purchaseID, reservationID,
		requestID, callID, string(entry.Kind), entry.Credits, entry.Actor, entry.Reason,
		entry.IdempotencyKey, entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert ledger: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) GetReservation(id domain.CreditReservationID) (domain.CreditReservation, error) {
	r, err := scanReservation(t.tx.QueryRow(t.ctx,
		`SELECT `+reservationColumns+` FROM credit_reservations WHERE id = $1 AND user_id = $2`,
		string(id), string(t.userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditReservation{}, fmt.Errorf("postgres: reservation %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.CreditReservation{}, fmt.Errorf("postgres: get reservation: %w", err)
	}
	return r, nil
}

func (t *postgresCreditTx) FindReservationByIdempotencyKey(userID domain.UserID, key string) (domain.CreditReservation, bool, error) {
	r, err := scanReservation(t.tx.QueryRow(t.ctx,
		`SELECT `+reservationColumns+` FROM credit_reservations WHERE user_id = $1 AND idempotency_key = $2`,
		string(userID), key))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditReservation{}, false, nil
	}
	if err != nil {
		return domain.CreditReservation{}, false, err
	}
	return r, true, nil
}

func (t *postgresCreditTx) ListReservations(userID domain.UserID) ([]domain.CreditReservation, error) {
	rows, err := t.tx.Query(t.ctx,
		`SELECT `+reservationColumns+` FROM credit_reservations WHERE user_id = $1 ORDER BY reserved_at, id`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list reservations: %w", err)
	}
	defer rows.Close()
	var out []domain.CreditReservation
	for rows.Next() {
		r, err := scanReservation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *postgresCreditTx) InsertReservation(r domain.CreditReservation) error {
	var callID *string
	if r.CallID != nil {
		v := string(*r.CallID)
		callID = &v
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO credit_reservations (`+reservationColumns+`) VALUES
		($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		string(r.ID), string(r.UserID), string(r.LotID), string(r.RequestID), callID, r.Credits,
		r.State, r.IdempotencyKey, r.ReservedAt, r.ConsumedAt, r.ReleasedAt, r.ReleaseReason)
	if err != nil {
		return fmt.Errorf("postgres: insert reservation: %w", mapCreditConflict(err))
	}
	return nil
}

func (t *postgresCreditTx) UpdateReservation(r domain.CreditReservation) error {
	var callID *string
	if r.CallID != nil {
		v := string(*r.CallID)
		callID = &v
	}
	tag, err := t.tx.Exec(t.ctx,
		`UPDATE credit_reservations SET call_id=$3, credits=$4, state=$5, consumed_at=$6,
			released_at=$7, release_reason=$8 WHERE id=$1 AND user_id=$2`,
		string(r.ID), string(r.UserID), callID, r.Credits, r.State, r.ConsumedAt, r.ReleasedAt, r.ReleaseReason)
	if err != nil {
		return fmt.Errorf("postgres: update reservation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: reservation %s: %w", r.ID, ports.ErrNotFound)
	}
	return nil
}

func (t *postgresCreditTx) FindStripeEvent(eventID string) (domain.ProcessedStripeEvent, bool, error) {
	ev, err := scanEvent(t.tx.QueryRow(t.ctx,
		`SELECT `+eventColumns+` FROM processed_stripe_events WHERE event_id = $1`, eventID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ProcessedStripeEvent{}, false, nil
	}
	if err != nil {
		return domain.ProcessedStripeEvent{}, false, err
	}
	return ev, true, nil
}

func (t *postgresCreditTx) InsertStripeEvent(event domain.ProcessedStripeEvent) error {
	var purchaseID *string
	if event.PurchaseID != nil {
		v := string(*event.PurchaseID)
		purchaseID = &v
	}
	_, err := t.tx.Exec(t.ctx,
		`INSERT INTO processed_stripe_events (`+eventColumns+`) VALUES ($1,$2,$3,$4,$5)`,
		event.EventID, event.Type, purchaseID, event.Outcome, event.ProcessedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert stripe event: %w", mapCreditConflict(err))
	}
	return nil
}

func nullStringValue(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func nullInt64(v *int64) *int64 {
	if v == nil {
		return nil
	}
	value := *v
	return &value
}
