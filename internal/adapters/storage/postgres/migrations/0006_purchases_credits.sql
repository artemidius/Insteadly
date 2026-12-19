-- 0006_purchases_credits.sql — Stage 3B: call-pack purchases, exactly-one expiring
-- credit lot per purchase, append-only credit ledger, reservations and the processed
-- Stripe event fence. Additive; no existing table is changed and no rows are seeded.
-- Price IDs live only in the reviewed server catalogue; this SQL contains no secrets
-- and no card/customer data.

CREATE TABLE purchases (
    id                          text PRIMARY KEY,
    user_id                     text NOT NULL REFERENCES users(id),
    offer_id                    text NOT NULL,
    offer_version               text NOT NULL,
    market_id                   text NOT NULL,
    market_timezone             text NOT NULL,
    credits                     integer NOT NULL CHECK (credits > 0),
    validity_months             integer NOT NULL CHECK (validity_months > 0),
    price_minor                 bigint NOT NULL CHECK (price_minor > 0),
    currency                    text NOT NULL,
    tax_treatment               text NOT NULL,
    stripe_price_id             text NOT NULL,
    stripe_checkout_session_id  text,
    stripe_payment_intent_id    text,
    stripe_receipt_url          text NOT NULL DEFAULT '',
    stripe_invoice_id           text NOT NULL DEFAULT '',
    stripe_dispute_id           text NOT NULL DEFAULT '',
    stripe_dispute_status       text NOT NULL DEFAULT '',
    status                      text NOT NULL,
    amount_subtotal_minor       bigint,
    amount_tax_minor            bigint,
    amount_total_minor          bigint,
    refunded_amount_minor       bigint NOT NULL DEFAULT 0 CHECK (refunded_amount_minor >= 0),
    idempotency_key             text NOT NULL,
    paid_at                     timestamptz,
    created_at                  timestamptz NOT NULL,
    updated_at                  timestamptz NOT NULL,
    CONSTRAINT purchases_status_check CHECK (status IN (
        'checkout_pending', 'paid', 'payment_failed', 'expired', 'partially_refunded',
        'refunded', 'chargeback_open', 'chargeback_won', 'chargeback_lost', 'needs_review'
    )),
    CONSTRAINT purchases_tax_check CHECK (tax_treatment IN ('pending_review', 'inclusive', 'exclusive')),
    CONSTRAINT purchases_currency_check CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT purchases_idempotency_unique UNIQUE (user_id, idempotency_key),
    CONSTRAINT purchases_session_unique UNIQUE (stripe_checkout_session_id),
    CONSTRAINT purchases_payment_intent_unique UNIQUE (stripe_payment_intent_id)
);
CREATE INDEX purchases_owner_idx ON purchases (user_id, created_at DESC, id DESC);
CREATE INDEX purchases_status_idx ON purchases (status);

CREATE TABLE credit_lots (
    id              text PRIMARY KEY,
    user_id         text NOT NULL REFERENCES users(id),
    purchase_id     text UNIQUE REFERENCES purchases(id) ON DELETE RESTRICT,
    source          text NOT NULL,
    offer_id        text NOT NULL DEFAULT '',
    offer_version   text NOT NULL DEFAULT '',
    market_id       text NOT NULL,
    market_timezone text NOT NULL,
    credits_granted integer NOT NULL CHECK (credits_granted > 0),
    expires_at      timestamptz NOT NULL,
    granted_by      text NOT NULL DEFAULT '',
    grant_reason    text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL,
    CONSTRAINT credit_lots_source_check CHECK (source IN ('purchase', 'admin_grant')),
    CONSTRAINT credit_lots_shape_check CHECK (
        (source = 'purchase' AND purchase_id IS NOT NULL) OR
        (source = 'admin_grant' AND purchase_id IS NULL AND granted_by <> '' AND grant_reason <> '')
    )
);
CREATE INDEX credit_lots_owner_expiry_idx ON credit_lots (user_id, expires_at, id);
CREATE INDEX credit_lots_due_idx ON credit_lots (expires_at);

CREATE TABLE credit_reservations (
    id              text PRIMARY KEY,
    user_id         text NOT NULL REFERENCES users(id),
    lot_id          text NOT NULL REFERENCES credit_lots(id) ON DELETE RESTRICT,
    request_id      text NOT NULL REFERENCES call_requests(id) ON DELETE RESTRICT,
    call_id         text,
    credits         integer NOT NULL CHECK (credits > 0),
    state           text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    reserved_at     timestamptz NOT NULL,
    consumed_at     timestamptz,
    released_at     timestamptz,
    release_reason  text NOT NULL DEFAULT '',
    CONSTRAINT credit_reservations_state_check CHECK (state IN ('reserved', 'consumed', 'released')),
    CONSTRAINT credit_reservations_released_check CHECK (state <> 'released' OR released_at IS NOT NULL),
    CONSTRAINT credit_reservations_consumed_check CHECK (state <> 'consumed' OR consumed_at IS NOT NULL)
);
CREATE INDEX credit_reservations_request_idx ON credit_reservations (request_id);
CREATE INDEX credit_reservations_owner_state_idx ON credit_reservations (user_id, state);

CREATE TABLE credit_ledger_entries (
    id              text PRIMARY KEY,
    user_id         text NOT NULL REFERENCES users(id),
    lot_id          text NOT NULL REFERENCES credit_lots(id) ON DELETE RESTRICT,
    purchase_id     text REFERENCES purchases(id) ON DELETE RESTRICT,
    reservation_id  text REFERENCES credit_reservations(id) ON DELETE RESTRICT,
    request_id      text REFERENCES call_requests(id) ON DELETE RESTRICT,
    call_id         text,
    kind            text NOT NULL,
    credits         integer NOT NULL,
    actor           text NOT NULL,
    reason          text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    created_at      timestamptz NOT NULL,
    CONSTRAINT credit_ledger_kind_check CHECK (kind IN (
        'grant', 'reserve', 'consume', 'release', 'expire', 'refund', 'adjustment'
    )),
    CONSTRAINT credit_ledger_credits_check CHECK (
        (kind = 'adjustment' AND credits <> 0) OR (kind <> 'adjustment' AND credits > 0)
    )
);
CREATE INDEX credit_ledger_owner_idx ON credit_ledger_entries (user_id, created_at DESC, id DESC);
CREATE INDEX credit_ledger_lot_idx ON credit_ledger_entries (lot_id, created_at);

CREATE TABLE processed_stripe_events (
    event_id     text PRIMARY KEY,
    type         text NOT NULL,
    purchase_id  text REFERENCES purchases(id) ON DELETE RESTRICT,
    outcome      text NOT NULL,
    processed_at timestamptz NOT NULL
);
