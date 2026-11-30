BEGIN;
CREATE TABLE orders (
    id TEXT NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id),
    status TEXT NOT NULL,
    accrual DOUBLE PRECISION,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    synced_at TIMESTAMPTZ DEFAULT NOW(),
    CONSTRAINT orders_number_unique EXCLUDE USING hash (id WITH =)
);
CREATE INDEX orders_user_id_idx ON orders (user_id);
CREATE INDEX orders_accrual_idx ON orders (accrual);
CREATE INDEX orders_synced_at_idx ON orders (synced_at);
COMMIT;
