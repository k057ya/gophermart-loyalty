package handler

import (
	"encoding/json"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// OrdersList возвращает заказы текущего пользователя от новых к старым.
func OrdersList(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {

	authenticatedUserID, _ := middleware.GetAuthenticatedUserID(req.Context())

	orders, err := storage.OrdersGetForUser(req.Context(), authenticatedUserID)
	if err != nil {
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	if len(orders) == 0 {
		resp.WriteHeader(http.StatusNoContent)
		return
	}

	body, err := json.Marshal(orders)
	if err != nil {
		log.Errorw("error marshalling orders", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	resp.Header().Set("Content-Type", "application/json")
	if _, err := resp.Write(body); err != nil {
		log.Warnw("failed to write orders response", "error", err)
	}

}
