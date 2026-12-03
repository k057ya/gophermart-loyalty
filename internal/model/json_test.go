package model

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestModelJSON(t *testing.T) {
	when := time.Date(2025, time.January, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{
			name:  "balance with exact decimal values",
			value: Balance{Current: "0.123456789012345678", Withdrawn: "42"},
			want:  `{"current":0.123456789012345678,"withdrawn":42}`,
		},
		{
			name:  "pending order omits accrual and internal fields",
			value: Order{ID: "00018", UserID: 1, Status: OrderStatusNew, CreatedDate: when, SyncDate: when},
			want:  `{"number":"00018","status":"NEW","uploaded_at":"2025-01-02T03:04:05Z"}`,
		},
		{
			name:  "processed order includes accrual",
			value: Order{ID: "18", Status: OrderStatusProcessed, Accrual: "12.500000000000000001", CreatedDate: when},
			want:  `{"number":"18","status":"PROCESSED","accrual":12.500000000000000001,"uploaded_at":"2025-01-02T03:04:05Z"}`,
		},
		{
			name:  "withdrawal with exact decimal sum",
			value: Withdrawal{OrderID: "42", Sum: "0.000000000000000001", ProcessedAt: when},
			want:  `{"order":"42","sum":0.000000000000000001,"processed_at":"2025-01-02T03:04:05Z"}`,
		},
		{
			name:  "user omits password hash",
			value: User{ID: 1, Login: "user", PasswordHash: "stored-hash", CreatedAt: when},
			want:  `{"id":1,"login":"user","created_at":"2025-01-02T03:04:05Z"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			var actual, expected map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.want), &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Errorf("JSON = %s, want %s", encoded, tt.want)
			}
		})
	}
}
