package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/k057ya/gophermart-loyalty/internal/model"
)

// ErrInsufficientBalance означает, что сумма списания превышает доступный баланс.
var ErrInsufficientBalance = errors.New("insufficient balance")

// ErrInvalidWithdrawalAmount означает, что сумму нельзя представить положительным конечным NUMERIC.
var ErrInvalidWithdrawalAmount = errors.New("invalid withdrawal amount")

// ErrWithdrawalOrderUsed означает, что номер использован для другого списания.
var ErrWithdrawalOrderUsed = errors.New("order already used for a withdrawal")

// WithdrawalCreate проверяет баланс и записывает списание в одной транзакции.
// Повтор с тем же пользователем, номером заказа и суммой возвращает успех без новой записи.
func (s *DBStorage) WithdrawalCreate(ctx context.Context, userID int64, orderID, amount string) error {
	if !AmountFitsNumeric(amount) {
		return ErrInvalidWithdrawalAmount
	}
	tx, err := s.connection.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin withdrawal: %w", err)
	}
	defer tx.Rollback()

	// Блокировка строки пользователя выполняет его списания последовательно.
	// При READ COMMITTED следующий запрос увидит списания, подтверждённые во время ожидания.
	var amountValid bool
	err = tx.QueryRowContext(ctx, `
		SELECT $2::numeric > 0 AND $2 < 'Infinity'
		FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID, amount).Scan(&amountValid)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && (pgErr.Code == pgerrcode.NumericValueOutOfRange || pgErr.Code == pgerrcode.InvalidTextRepresentation):
		return ErrInvalidWithdrawalAmount
	case err != nil:
		return fmt.Errorf("lock user for withdrawal: %w", err)
	case !amountValid:
		return ErrInvalidWithdrawalAmount
	}

	// Сначала проверяем повтор, поскольку первое успешное списание уже уменьшило баланс.
	var sameWithdrawal bool
	err = tx.QueryRowContext(ctx, `
		SELECT user_id = $1 AND amount = $3
		FROM withdrawals
		WHERE order_id = $2`, userID, orderID, amount).Scan(&sameWithdrawal)
	switch {
	case err == nil && sameWithdrawal:
		return nil
	case err == nil:
		return ErrWithdrawalOrderUsed
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("find existing withdrawal: %w", err)
	}

	var sufficient bool
	err = tx.QueryRowContext(ctx, `
		SELECT $2 <= current_balance
		FROM user_balance($1)`, userID, amount).Scan(&sufficient)
	if err != nil {
		return fmt.Errorf("check withdrawal balance: %w", err)
	}
	if !sufficient {
		return ErrInsufficientBalance
	}

	var withdrawalID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO withdrawals (user_id, order_id, amount)
		VALUES ($1, $2, $3)
		ON CONFLICT ON CONSTRAINT withdrawals_order_unique DO NOTHING
		RETURNING id`, userID, orderID, amount).Scan(&withdrawalID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWithdrawalOrderUsed
	}
	if err != nil {
		return fmt.Errorf("insert withdrawal: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit withdrawal: %w", err)
	}
	return nil
}

// WithdrawalsGetForUser возвращает списания пользователя по убыванию времени обработки.
func (s *DBStorage) WithdrawalsGetForUser(ctx context.Context, userID int64) ([]model.Withdrawal, error) {
	rows, err := s.connection.QueryContext(ctx, `
		SELECT order_id, amount, processed_at
		FROM withdrawals
		WHERE user_id = $1
		ORDER BY processed_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("get withdrawals for user: %w", err)
	}
	defer rows.Close()

	var withdrawals []model.Withdrawal
	for rows.Next() {
		var withdrawal model.Withdrawal
		if err := rows.Scan(&withdrawal.OrderID, &withdrawal.Sum, &withdrawal.ProcessedAt); err != nil {
			return nil, fmt.Errorf("scan withdrawal: %w", err)
		}
		withdrawals = append(withdrawals, withdrawal)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read withdrawals for user: %w", err)
	}
	return withdrawals, nil
}
