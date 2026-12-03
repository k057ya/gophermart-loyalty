package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/k057ya/gophermart-loyalty/internal/model"
)

// ErrLoginTaken означает, что пользователь с таким логином уже существует.
var ErrLoginTaken = errors.New("login is taken")

// UserCreate сохраняет пользователя с хешем пароля и заполняет его идентификатор.
func (s *DBStorage) UserCreate(ctx context.Context, user *model.User) error {
	var id int64
	err := s.connection.QueryRowContext(
		ctx,
		`INSERT INTO users (login, password, created_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (login) DO NOTHING
		 RETURNING id`,
		user.Login, user.PasswordHash,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLoginTaken
	}
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}

	user.ID = id
	return nil
}

// UserGetByLogin возвращает пользователя вместе с хешем пароля для проверки при входе.
func (s *DBStorage) UserGetByLogin(login string) (model.User, error) {
	var user model.User

	err := s.connection.QueryRow(
		`SELECT id, login, password, created_at
		 FROM users
		 WHERE login = $1`,
		login,
	).Scan(&user.ID, &user.Login, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		return user, fmt.Errorf("get user by login: %w", err)
	}
	return user, nil
}

// UserCreateToken выдаёт случайный токен и сохраняет его SHA-256-хеш со сроком действия 24 часа.
func (s *DBStorage) UserCreateToken(ctx context.Context, user *model.User) (string, error) {
	var randomBytes [32]byte
	rand.Read(randomBytes[:])
	token := base64.RawURLEncoding.EncodeToString(randomBytes[:])
	hash := sha256.Sum256([]byte(token))

	_, err := s.connection.ExecContext(
		ctx,
		`INSERT INTO tokens (user_id, token_hash, valid_until)
		 VALUES ($1, $2, CURRENT_TIMESTAMP + INTERVAL '24 hours')`,
		user.ID, hash[:],
	)
	if err != nil {
		return "", fmt.Errorf("create user token: %w", err)
	}
	return token, nil
}

// UserGetByToken ищет владельца токена по хешу и проверяет срок действия.
func (s *DBStorage) UserGetByToken(ctx context.Context, token string) (model.User, error) {
	hash := sha256.Sum256([]byte(token))
	var user model.User
	var createdAt sql.NullTime
	err := s.connection.QueryRowContext(
		ctx,
		`SELECT u.id, u.login, u.created_at
		 FROM tokens AS t
		 JOIN users AS u ON u.id = t.user_id
		 WHERE t.token_hash = $1 AND t.valid_until > CURRENT_TIMESTAMP`,
		hash[:],
	).Scan(&user.ID, &user.Login, &createdAt)
	if err != nil {
		return model.User{}, fmt.Errorf("get user by token: %w", err)
	}

	user.CreatedAt = createdAt.Time
	return user, nil
}
