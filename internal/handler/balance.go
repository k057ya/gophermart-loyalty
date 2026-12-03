package handler

import (
	"encoding/json"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// Balance возвращает доступные баллы и общую сумму списаний текущего пользователя.
func Balance(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	ctx := req.Context()
	userID, ok := middleware.GetAuthenticatedUserID(ctx)
	if !ok {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}

	balance, err := storage.BalanceGetForUser(ctx, userID)
	if err != nil {
		log.Errorw("failed to load balance", "user_id", userID, "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	body, err := json.Marshal(balance)
	if err != nil {
		log.Errorw("failed to encode balance", "user_id", userID, "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}
	resp.Header().Set("Content-Type", "application/json")
	if _, err := resp.Write(body); err != nil {
		log.Warnw("failed to write balance response", "error", err)
	}
}
