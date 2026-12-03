package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.uber.org/zap"
)

func TestAuthRejectsMalformedHeaders(t *testing.T) {
	for name, header := range map[string]string{
		"missing":       "",
		"wrong scheme":  "Basic token",
		"missing token": "Bearer",
		"extra parts":   "Bearer token extra",
	} {
		t.Run(name, func(t *testing.T) {
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("called the next handler without valid credentials")
			})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", header)
			resp := httptest.NewRecorder()
			Auth(nil, zap.NewNop().Sugar())(next).ServeHTTP(resp, req)
			if resp.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", resp.Code, http.StatusUnauthorized)
			}
		})
	}
}
