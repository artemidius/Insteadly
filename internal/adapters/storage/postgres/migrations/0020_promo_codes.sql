-- 0020_promo_codes.sql — Stage 2 admin promo codes and the Stage 3 activation shape.
-- Additive: no existing rows are rewritten and no promo code is seeded. Stage 2 stores
-- the points value and prepares the credit-lot source link; it creates no credits.
--
-- The activation deadline is an exclusive UTC instant (date-only input at 00:00Z).
-- activations_used is the monotonic total-limit counter; Stage 3 maintains it in the same
-- transaction as an activation and the unique per-user primary key.

CREATE TABLE promo_codes (
    id               text PRIMARY KEY,
    code             text NOT NULL,
    points           integer NOT NULL CHECK (points > 0),
    activate_before  timestamptz NOT NULL,
    activation_limit integer NOT NULL DEFAULT 1 CHECK (activation_limit > 0),
    activations_used integer NOT NULL DEFAULT 0,
    created_by       text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at       timestamptz NOT NULL,
    CONSTRAINT promo_codes_code_unique UNIQUE (code),
    CONSTRAINT promo_codes_code_format CHECK (code ~ '^[0123456789ABCDEFGHJKMNPQRSTVWXYZ]{12}$'),
    CONSTRAINT promo_codes_activations_used_check
        CHECK (activations_used >= 0 AND activations_used <= activation_limit)
);
CREATE INDEX promo_codes_created_idx ON promo_codes (created_at DESC, id DESC);

CREATE TABLE promo_code_activations (
    promo_code_id text NOT NULL REFERENCES promo_codes(id) ON DELETE RESTRICT,
    user_id       text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    activated_at  timestamptz NOT NULL,
    credit_lot_id text NOT NULL UNIQUE REFERENCES credit_lots(id) ON DELETE RESTRICT,
    PRIMARY KEY (promo_code_id, user_id)
);
CREATE INDEX promo_code_activations_user_idx
    ON promo_code_activations (user_id, activated_at DESC);

-- Stage 3 grants credits through the existing credit-lot shape. A promo lot has no
-- purchase and carries explicit grant actor/reason text like an admin grant. No lot is
-- created in Stage 2.
ALTER TABLE credit_lots DROP CONSTRAINT credit_lots_source_check;
ALTER TABLE credit_lots ADD CONSTRAINT credit_lots_source_check
    CHECK (source IN ('purchase', 'admin_grant', 'promo'));

ALTER TABLE credit_lots DROP CONSTRAINT credit_lots_shape_check;
ALTER TABLE credit_lots ADD CONSTRAINT credit_lots_shape_check CHECK (
    (source = 'purchase' AND purchase_id IS NOT NULL) OR
    (source = 'admin_grant' AND purchase_id IS NULL AND granted_by <> '' AND grant_reason <> '') OR
    (source = 'promo' AND purchase_id IS NULL AND granted_by <> '' AND grant_reason <> '')
);
