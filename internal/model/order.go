package model

import (
	"encoding/json"
	"time"
)

// OrderStatus описывает состояние заказа в Гофермарте.
type OrderStatus string

// Статусы заказов, которые Гофермарт хранит в PostgreSQL и возвращает через API.
const (
	OrderStatusNew        OrderStatus = "NEW"
	OrderStatusProcessing OrderStatus = "PROCESSING"
	OrderStatusInvalid    OrderStatus = "INVALID"
	OrderStatusProcessed  OrderStatus = "PROCESSED"
)

// Order хранит номер заказа, статус расчёта, начисление и время загрузки.
type Order struct {
	ID          string      `json:"number" db:"id"`
	UserID      int64       `json:"-" db:"user_id"`
	Status      OrderStatus `json:"status" db:"status"`
	Accrual     json.Number `json:"accrual,omitempty" db:"accrual"`
	CreatedDate time.Time   `json:"uploaded_at" db:"created_at"`
	SyncDate    time.Time   `json:"-" db:"synced_at"`
}
