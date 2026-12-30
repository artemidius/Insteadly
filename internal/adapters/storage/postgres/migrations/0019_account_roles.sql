-- 0019_account_roles.sql — Stage 1 admin access: account role and reversible access
-- suspension marker. Additive; existing accounts become ordinary active users. No rows
-- are seeded and the lifecycle status keeps its active/deletion_requested meaning.

ALTER TABLE users
    ADD COLUMN role text NOT NULL DEFAULT 'user',
    ADD COLUMN suspended_at timestamptz;

ALTER TABLE users
    ADD CONSTRAINT users_role_check CHECK (role IN ('user', 'admin'));

-- Current-user listing ordered by registration date.
CREATE INDEX users_current_created_idx
    ON users (created_at DESC, id DESC)
    WHERE status <> 'deletion_requested';

-- "Is there another eligible admin?" check: role admin, lifecycle active, not suspended.
CREATE INDEX users_admin_eligible_idx
    ON users (id)
    WHERE role = 'admin' AND status = 'active' AND suspended_at IS NULL;
