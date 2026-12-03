package repository

import (
	"context"
	"fmt"

	"github.com/k057ya/gophermart-loyalty/internal/model"
)

// BalanceGetForUser читает остаток и сумму списаний из той же SQL-функции, что используется при списании.
func (s *DBStorage) BalanceGetForUser(ctx context.Context, userID int64) (model.Balance, error) {
	var balance model.Balance
	err := s.connection.QueryRowContext(ctx, `
		SELECT current_balance, withdrawn
		FROM user_balance($1)`, userID).Scan(&balance.Current, &balance.Withdrawn)
	if err != nil {
		return model.Balance{}, fmt.Errorf("get user balance: %w", err)
	}
	return balance, nil
}
