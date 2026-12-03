BEGIN;

SET LOCAL extra_float_digits = 3;

ALTER TABLE orders
    ALTER COLUMN accrual TYPE NUMERIC USING accrual::text::numeric;

COMMIT;
