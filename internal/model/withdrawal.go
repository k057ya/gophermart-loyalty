package model

import (
	"encoding/json"
	"time"
)

type Withdrawal struct {
	OrderID     string      `json:"order"`
	Sum         json.Number `json:"sum"`
	ProcessedAt time.Time   `json:"processed_at"`
}
