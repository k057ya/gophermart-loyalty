package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/k057ya/gophermart-loyalty/internal/model"
)

// ErrOrderOwnedByAnotherUser означает, что номер заказа уже закреплён за другим пользователем.
var ErrOrderOwnedByAnotherUser = errors.New("order is owned by another user")

// OrdersGetForProcessing выбирает номера заказов NEW и PROCESSING для опроса Accrual.
// Выборка пропускает заблокированные строки и сразу обновляет время последней попытки.
func (s *DBStorage) OrdersGetForProcessing(ctx context.Context) []model.Order {
	const batchSize = 100
	var syncInterval = 1 * time.Second

	rows, err := s.connection.QueryContext(ctx, `
		WITH batch AS (
			SELECT id
			FROM orders
			WHERE status IN ('NEW', 'PROCESSING')
			  AND (synced_at IS NULL OR synced_at <= NOW() - ($2::double precision * INTERVAL '1 second'))
			ORDER BY synced_at NULLS FIRST, id
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE orders AS o
		SET synced_at = NOW()
		FROM batch
		WHERE o.id = batch.id
		RETURNING o.id`, batchSize, syncInterval.Seconds())
	if err != nil {
		s.log.Errorw("get orders for processing", "error", err)
		return nil
	}
	defer rows.Close()

	var orders []model.Order
	for rows.Next() {
		var order model.Order
		if err := rows.Scan(&order.ID); err != nil {
			s.log.Errorw("scan order for processing", "error", err)
			return nil
		}
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		s.log.Errorw("read orders for processing", "error", err)
		return nil
	}

	return orders
}

// OrderCreate сохраняет новый заказ и возвращает false без ошибки при повторной загрузке владельцем.
func (s *DBStorage) OrderCreate(ctx context.Context, number string, userID int64) (bool, error) {
	var ownerID int64
	err := s.connection.QueryRowContext(ctx, `
		INSERT INTO orders (id, user_id, status)
		VALUES ($1, $2, $3)
		ON CONFLICT ON CONSTRAINT orders_number_unique DO NOTHING
		RETURNING user_id`, number, userID, model.OrderStatusNew).Scan(&ownerID)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("create order: %w", err)
	}

	// После конфликта отдельный запрос видит строку, сохранённую параллельной вставкой.
	err = s.connection.QueryRowContext(ctx, `SELECT user_id FROM orders WHERE id = $1`, number).Scan(&ownerID)
	if err != nil {
		return false, fmt.Errorf("get order owner: %w", err)
	}
	if ownerID != userID {
		return false, ErrOrderOwnedByAnotherUser
	}
	return false, nil
}

// OrdersUpdate записывает результаты опроса одной транзакцией.
// Условия обновления сохраняют окончательные статусы и предотвращают возврат из PROCESSING в NEW.
func (s *DBStorage) OrdersUpdate(ctx context.Context, batch []model.Order) error {
	if len(batch) == 0 {
		return nil
	}

	tx, err := s.connection.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin order updates: %w", err)
	}
	defer tx.Rollback()

	for _, order := range batch {
		_, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = $2,
			    accrual = CASE WHEN $2 = 'PROCESSED' THEN NULLIF(NULLIF($3::text, '')::numeric, 0) END
			WHERE id = $1
			  AND (status = 'NEW' OR (status = 'PROCESSING' AND $2 <> 'NEW'))`,
			order.ID, order.Status, order.Accrual.String())
		if err != nil {
			return fmt.Errorf("update order %q: %w", order.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit order updates: %w", err)
	}
	return nil
}

// OrdersGetForUser возвращает заказы пользователя по убыванию времени загрузки.
func (s *DBStorage) OrdersGetForUser(ctx context.Context, userID int64) ([]model.Order, error) {
	var orders []model.Order
	rows, err := s.connection.QueryContext(ctx, `
		SELECT id, status, NULLIF(accrual, 0)::text, created_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC`, userID)
	if err != nil {
		s.log.Errorw("get orders for user", "user_id", userID, "error", err)
		return nil, fmt.Errorf("get orders for user: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var order model.Order
		var amount sql.NullString
		if err := rows.Scan(&order.ID, &order.Status, &amount, &order.CreatedDate); err != nil {
			s.log.Errorw("scan order", "user_id", userID, "error", err)
			return nil, fmt.Errorf("scan order: %w", err)
		}
		order.Accrual = json.Number(amount.String)
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		s.log.Errorw("read orders for user", "user_id", userID, "error", err)
		return nil, fmt.Errorf("read orders for user: %w", err)
	}

	return orders, nil

}
