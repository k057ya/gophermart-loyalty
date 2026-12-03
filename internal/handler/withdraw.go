package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// Withdraw проверяет номер заказа и передаёт запрос на списание баллов в хранилище.
func Withdraw(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	ctx := req.Context()
	userID, ok := middleware.GetAuthenticatedUserID(ctx)
	if !ok {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}

	var input struct {
		Order string `json:"order"`
		Sum   any    `json:"sum"`
	}
	decoder := json.NewDecoder(req.Body)
	// Передаём числовой литерал в PostgreSQL без преобразования во float64.
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}
	amount, ok := input.Sum.(json.Number)
	if !ok {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}
	if input.Order == "" || !validOrderNumber([]byte(input.Order)) {
		resp.WriteHeader(http.StatusUnprocessableEntity)
		return
	}

	err := storage.WithdrawalCreate(ctx, userID, input.Order, amount.String())
	switch {
	case errors.Is(err, repository.ErrInvalidWithdrawalAmount):
		resp.WriteHeader(http.StatusBadRequest)
	case errors.Is(err, repository.ErrInsufficientBalance):
		resp.WriteHeader(http.StatusPaymentRequired)
	case errors.Is(err, repository.ErrWithdrawalOrderUsed):
		resp.WriteHeader(http.StatusUnprocessableEntity)
	case err != nil:
		log.Errorw("failed to store withdrawal", "user_id", userID, "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
	default:
		resp.WriteHeader(http.StatusOK)
	}
}
