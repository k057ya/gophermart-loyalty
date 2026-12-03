package model

import (
	"encoding/json"
	"time"
)

// Withdrawal описывает выполненное списание баллов в счёт заказа.
type Withdrawal struct {
	OrderID     string      `json:"order"`
	Sum         json.Number `json:"sum"`
	ProcessedAt time.Time   `json:"processed_at"`
}
