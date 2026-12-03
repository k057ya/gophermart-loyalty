package handler

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// Order принимает номер заказа в формате text/plain и привязывает его к пользователю.
// Повторная загрузка владельцем возвращает 200, а первая загрузка возвращает 202.
func Order(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	ctx := req.Context()
	userID, ok := middleware.GetAuthenticatedUserID(ctx)
	if !ok {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}

	contentType, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || contentType != "text/plain" {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}

	number, err := io.ReadAll(req.Body)
	if err != nil || len(number) == 0 {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}
	if !validOrderNumber(number) {
		resp.WriteHeader(http.StatusUnprocessableEntity)
		return
	}

	created, err := storage.OrderCreate(ctx, string(number), userID)
	switch {
	case errors.Is(err, repository.ErrOrderOwnedByAnotherUser):
		resp.WriteHeader(http.StatusConflict)
	case err != nil:
		log.Errorw("failed to store order", "user_id", userID, "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
	case created:
		resp.WriteHeader(http.StatusAccepted)
	default:
		resp.WriteHeader(http.StatusOK)
	}
}

// validOrderNumber проверяет цифры и контрольную сумму по алгоритму Луна.
// Удвоение начинается со второй цифры справа.
func validOrderNumber(number []byte) bool {
	sum := 0
	double := false
	for i := len(number) - 1; i >= 0; i-- {
		if number[i] < '0' || number[i] > '9' {
			return false
		}
		digit := int(number[i] - '0')
		if double {
			digit *= 2
			if digit > 9 {
				digit -= 9
			}
		}
		sum += digit
		double = !double
	}
	return sum%10 == 0
}
