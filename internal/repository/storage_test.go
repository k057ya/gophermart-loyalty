package repository_test

import (
	"testing"

	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

func TestNewDBStorageRejectsInvalidDSN(t *testing.T) {
	storage, err := repository.NewDBStorage("postgres://%zz", zap.NewNop().Sugar())
	if err == nil || storage != nil {
		t.Fatal("expected an error and no storage for an invalid DSN")
	}
}
