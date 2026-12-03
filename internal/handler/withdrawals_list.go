package handler

import (
	"encoding/json"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// WithdrawalsList возвращает списания текущего пользователя от новых к старым.
func WithdrawalsList(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	ctx := req.Context()
	userID, ok := middleware.GetAuthenticatedUserID(ctx)
	if !ok {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}

	withdrawals, err := storage.WithdrawalsGetForUser(ctx, userID)
	if err != nil {
		log.Errorw("failed to load withdrawals", "user_id", userID, "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}
	if len(withdrawals) == 0 {
		resp.WriteHeader(http.StatusNoContent)
		return
	}

	resp.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(resp).Encode(withdrawals); err != nil {
		log.Warnw("failed to encode withdrawals response", "error", err)
	}
}
