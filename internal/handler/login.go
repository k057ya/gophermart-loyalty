package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// Login ищет пользователя по логину, проверяет bcrypt-хеш и при успехе выдаёт токен.
func Login(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	var credentials credentialsRequest
	if err := json.NewDecoder(req.Body).Decode(&credentials); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}

	user, err := storage.UserGetByLogin(credentials.Login)
	if errors.Is(err, sql.ErrNoRows) {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}
	if err != nil {
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	if err := user.CheckPassword(credentials.Password); err != nil {
		resp.WriteHeader(http.StatusUnauthorized)
		return
	}

	token, err := storage.UserCreateToken(req.Context(), &user)
	if err != nil {
		log.Errorw("failed to create auth token", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	resp.Header().Add("Authorization", "Bearer "+token)
	resp.WriteHeader(http.StatusOK)
}
