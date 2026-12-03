package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/k057ya/gophermart-loyalty/internal/service"
	"go.uber.org/zap"
)

func TestRoutesRejectInvalidRequests(t *testing.T) {
	router := service.NewRouter(nil, zap.NewNop().Sugar())
	tests := []struct {
		method string
		path   string
		body   string
		status int
	}{
		{http.MethodPost, "/register", `{"login":`, http.StatusBadRequest},
		{http.MethodPost, "/register", `{"login":"alice","password":""}`, http.StatusBadRequest},
		{http.MethodPost, "/register", `{"login":"alice","password":"` + strings.Repeat("a", 73) + `"}`, http.StatusBadRequest},
		{http.MethodPost, "/login", `["alice"]`, http.StatusBadRequest},
		{http.MethodPost, "/orders", "00018", http.StatusUnauthorized},
		{http.MethodGet, "/orders", "", http.StatusUnauthorized},
		{http.MethodGet, "/balance", "", http.StatusUnauthorized},
		{http.MethodPost, "/balance/withdraw", "", http.StatusUnauthorized},
		{http.MethodGet, "/withdrawals", "", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			resp := serveRequest(t, router, tt.method, tt.path, "application/json", "", tt.body)
			checkStatus(t, resp, tt.status)
		})
	}
}

func serveRequest(t *testing.T, router http.Handler, method, path, mediaType, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/user"+path, strings.NewReader(body))
	if mediaType != "" {
		req.Header.Set("Content-Type", mediaType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}

func checkStatus(t *testing.T, resp *httptest.ResponseRecorder, want int) {
	t.Helper()
	if resp.Code != want {
		t.Fatalf("HTTP status = %d, want %d (body: %q)", resp.Code, want, resp.Body)
	}
}
