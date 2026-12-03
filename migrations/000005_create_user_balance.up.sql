-- Единый расчёт остатка для чтения баланса и проверки списания.
CREATE FUNCTION user_balance(balance_user_id BIGINT)
RETURNS TABLE (current_balance NUMERIC, withdrawn NUMERIC)
LANGUAGE sql STABLE
AS $$
    SELECT credits.total - debits.total, debits.total
    FROM (
        SELECT COALESCE(SUM(accrual), 0) AS total
        FROM orders
        WHERE user_id = balance_user_id AND status = 'PROCESSED'
    ) AS credits
    CROSS JOIN (
        SELECT COALESCE(SUM(amount), 0) AS total
        FROM withdrawals
        WHERE user_id = balance_user_id
    ) AS debits;
$$;
