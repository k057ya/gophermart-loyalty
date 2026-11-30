//go:build integration

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/testutil"
	"go.uber.org/zap"
)

func TestAuthValidatesBearerToken(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	user := &model.User{Credentials: model.Credentials{Login: "alice"}}
	if err := storage.UserCreate(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	token, err := storage.UserCreateToken(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		token        string
		wantStatus   int
		closeStorage bool
	}{
		{name: "valid", token: token, wantStatus: http.StatusNoContent},
		{name: "unknown", token: "unknown", wantStatus: http.StatusUnauthorized},
		{name: "storage unavailable", token: token, wantStatus: http.StatusInternalServerError, closeStorage: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.closeStorage {
				if err := storage.Close(); err != nil {
					t.Fatal(err)
				}
			}
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if id, ok := GetAuthenticatedUserID(r.Context()); !ok || id != user.ID {
					t.Errorf("authenticated user = %d, %t, want %d, true", id, ok, user.ID)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			handler := Auth(storage, zap.NewNop().Sugar())(next)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)
			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, req)
			if resp.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", resp.Code, tt.wantStatus)
			}
			if wantCalled := tt.wantStatus == http.StatusNoContent; called != wantCalled {
				t.Errorf("next handler called = %t, want %t", called, wantCalled)
			}
		})
	}
}
