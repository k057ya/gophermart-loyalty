package model

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCredentialsPassword(t *testing.T) {
	const password = "loyalty-test-password"
	var credentials Credentials

	hash, err := credentials.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" || hash == password {
		t.Fatal("expected a nonempty password hash")
	}

	credentials.Password = hash
	if err := credentials.Check(password); err != nil {
		t.Fatalf("check matching password: %v", err)
	}
	if err := credentials.Check("different-password"); !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		t.Fatalf("check wrong password = %v, want password mismatch", err)
	}
}

func TestHashPasswordRejectsOversizedInput(t *testing.T) {
	var credentials Credentials
	_, err := credentials.HashPassword(strings.Repeat("a", 73))
	if !errors.Is(err, bcrypt.ErrPasswordTooLong) {
		t.Fatalf("HashPassword error = %v, want %v", err, bcrypt.ErrPasswordTooLong)
	}
}
