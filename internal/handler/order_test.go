package handler

import "testing"

func TestValidOrderNumber(t *testing.T) {
	tests := []struct {
		name   string
		number string
		valid  bool
	}{
		{"odd number of digits", "79927398713", true},
		{"even number of digits", "9278923470", true},
		{"leading zeroes", "00018", true},
		{"more than 64 bits", "1234567890123456789012345678909", true},
		{"wrong check digit", "79927398714", false},
		{"embedded punctuation", "79927-398713", false},
		{"non-ASCII digit", "７9927398713", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validOrderNumber([]byte(tt.number)); got != tt.valid {
				t.Errorf("validOrderNumber(%q) = %t, want %t", tt.number, got, tt.valid)
			}
		})
	}
}
