// Package model определяет структуры данных Гофермарта.
package model

import (
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// User представляет учётную запись в PostgreSQL.
type User struct {
	ID           int64     `json:"id" db:"id"`
	Login        string    `json:"login" db:"login"`
	PasswordHash string    `json:"-" db:"password"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
}

// Token содержит идентификатор пользователя, связанного с токеном.
type Token struct {
	UserID int64 `json:"user_id" db:"user_id"`
}

// ErrInvalidPassword означает, что пароль не подходит для bcrypt.
var ErrInvalidPassword = errors.New("password must contain 1 to 72 bytes without NUL")

// HashPassword вычисляет bcrypt-хеш переданного пароля.
func HashPassword(password string) (string, error) {
	if !validPassword(password) {
		return "", ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// CheckPassword сравнивает переданный пароль с сохранённым хешем.
func (u *User) CheckPassword(password string) error {
	if !validPassword(password) {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password))
}

func validPassword(password string) bool {
	return password != "" && len(password) <= 72 && !strings.ContainsRune(password, 0)
}
