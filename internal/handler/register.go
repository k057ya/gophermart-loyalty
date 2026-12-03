// Package handler реализует пользовательские маршруты HTTP API Гофермарта.
package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

type credentialsRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// Register создаёт пользователя с уникальным логином и выдаёт токен в заголовке Authorization.
func Register(resp http.ResponseWriter, req *http.Request, storage *repository.DBStorage, log *zap.SugaredLogger) {
	ctx := req.Context()
	var credentials credentialsRequest
	if err := json.NewDecoder(req.Body).Decode(&credentials); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}

	passwordHash, err := model.HashPassword(credentials.Password)
	if errors.Is(err, model.ErrInvalidPassword) {
		resp.WriteHeader(http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Errorw("failed to hash password", "error", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	user := &model.User{Login: credentials.Login, PasswordHash: passwordHash}
	err = storage.UserCreate(ctx, user)
	if err != nil {
		if errors.Is(err, repository.ErrLoginTaken) {
			log.Errorw("failed to register user as login is taken", err)
			resp.WriteHeader(http.StatusConflict)
			return
		}
		log.Errorw("failed to store user", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	token, err := storage.UserCreateToken(ctx, user)
	if err != nil {
		log.Errorw("failed to create auth token", err)
		resp.WriteHeader(http.StatusInternalServerError)
		return
	}

	resp.Header().Add("Authorization", "Bearer "+token)
	resp.WriteHeader(http.StatusOK)
}
