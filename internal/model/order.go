package model

import "time"

type OrderStatus string

const (
	OrderStatusNew        OrderStatus = "NEW"
	OrderStatusProcessing OrderStatus = "PROCESSING"
	OrderStatusInvalid    OrderStatus = "INVALID"
	OrderStatusProcessed  OrderStatus = "PROCESSED"
)

type Order struct {
	ID          string      `json:"number" db:"id"`
	UserID      int64       `json:"-" db:"user_id"`
	Status      OrderStatus `json:"status" db:"status"`
	Accrual     float64     `json:"accrual,omitempty" db:"accrual"`
	CreatedDate time.Time   `json:"uploaded_at" db:"created_at"`
	SyncDate    time.Time   `json:"-" db:"synced_at"`
}
