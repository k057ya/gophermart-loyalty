//go:build integration

package accrual_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startBundledAccrual(t *testing.T) string {
	t.Helper()
	const port = "8080/tcp"
	binary := filepath.Join("cmd", "accrual", "accrual_linux_amd64")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	// Бинарник Accrual для Linux собран для amd64 и требует glibc.
	container, err := testcontainers.Run(ctx, "debian:bookworm-slim",
		testcontainers.WithImagePlatform("linux/amd64"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath:      binary,
			ContainerFilePath: "/accrual",
			FileMode:          0o755,
		}),
		testcontainers.WithEntrypoint("/accrual"),
		testcontainers.WithCmd("-a", ":8080"),
		testcontainers.WithExposedPorts(port),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/api/orders/79927398713").
			WithPort(port).
			WithStatusCodeMatcher(func(status int) bool { return status == http.StatusNoContent })),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start Accrual container: %v", err)
	}
	endpoint, err := container.PortEndpoint(ctx, port, "http")
	if err != nil {
		t.Fatalf("get Accrual endpoint: %v", err)
	}
	return endpoint
}
