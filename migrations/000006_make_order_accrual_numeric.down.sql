BEGIN;

ALTER TABLE orders
    ALTER COLUMN accrual TYPE DOUBLE PRECISION USING accrual::double precision;

COMMIT;
