package repository

import (
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

// AmountFitsNumeric проверяет, что PostgreSQL может сохранить конечное число целиком.
func AmountFitsNumeric(amount string) bool {
	const maxIntegerDigits = 131072
	const maxFractionalDigits = 16383

	var number pgtype.Numeric
	if err := number.ScanScientific(amount); err != nil || number.Int == nil || number.Exp < -maxFractionalDigits {
		return false
	}
	digits := strings.TrimPrefix(number.Int.String(), "-")
	return len(digits)+int(number.Exp) <= maxIntegerDigits
}
