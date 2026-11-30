//go:build integration

package testutil

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.uber.org/zap"
)

// OpenPostgres starts an isolated container and applies the application's migrations.
func OpenPostgres(t *testing.T) (*repository.DBStorage, *sql.DB) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("gophermart_test"),
		postgres.WithUsername("gophermart"),
		postgres.WithPassword("gophermart"),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start PostgreSQL container: %v", err)
	}
	dsn, err := container.ConnectionString(ctx, "sslmode=disable", "connect_timeout=10")
	if err != nil {
		t.Fatalf("get PostgreSQL connection string: %v", err)
	}

	// NewDBStorage resolves the migration directory relative to the working directory.
	t.Chdir("../..")
	storage, err := repository.NewDBStorage(dsn, zap.NewNop().Sugar())
	if storage != nil {
		t.Cleanup(func() {
			if err := storage.Close(); err != nil {
				t.Errorf("close test storage: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatalf("initialize test storage: %v", err)
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return storage, db
}
