package model

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestUserCheckPassword(t *testing.T) {
	password := strings.Repeat("a", 72)
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" || hash == password {
		t.Fatal("expected a nonempty password hash")
	}

	user := User{PasswordHash: hash}
	if err := user.CheckPassword(password); err != nil {
		t.Fatalf("check matching password: %v", err)
	}
	for _, candidate := range []string{"different-password", password + "b"} {
		if err := user.CheckPassword(candidate); !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			t.Errorf("check invalid password = %v, want password mismatch", err)
		}
	}
}

func TestUserCheckPasswordRejectsEmptyPasswordForExistingHash(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword(nil, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := User{PasswordHash: string(hash)}
	if err := user.CheckPassword(""); !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		t.Errorf("check empty password = %v, want password mismatch", err)
	}
}

func TestHashPasswordRejectsInvalidInput(t *testing.T) {
	for name, password := range map[string]string{
		"empty":        "",
		"too long":     strings.Repeat("a", 73),
		"contains NUL": "pass\x00word",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := HashPassword(password); !errors.Is(err, ErrInvalidPassword) {
				t.Errorf("HashPassword error = %v, want %v", err, ErrInvalidPassword)
			}
		})
	}
}
