//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"github.com/k057ya/gophermart-loyalty/internal/service"
	"github.com/k057ya/gophermart-loyalty/internal/testutil"
	"go.uber.org/zap"
)

func TestRegisterReturnsUsableToken(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	router := service.NewRouter(storage, zap.NewNop().Sugar())
	const credentials = `{"login":"alice","password":"test-password"}`
	resp := serveRequest(t, router, http.MethodPost, "/register", "application/json", "", credentials)
	checkStatus(t, resp, http.StatusOK)
	token, ok := strings.CutPrefix(resp.Header().Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		t.Fatal("registration should return a bearer token")
	}

	resp = serveRequest(t, router, http.MethodGet, "/balance", "", token, "")
	checkStatus(t, resp, http.StatusOK)
	var balance model.Balance
	readJSON(t, resp, &balance)
	if balance.Current != "0" || balance.Withdrawn != "0" {
		t.Errorf("new user balance = %+v, want both amounts zero", balance)
	}

	resp = serveRequest(t, router, http.MethodPost, "/register", "application/json", "", credentials)
	checkStatus(t, resp, http.StatusConflict)
}

func TestLoginVerifiesRegisteredPassword(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	router := service.NewRouter(storage, zap.NewNop().Sugar())
	const credentials = `{"login":"alice","password":"known-password"}`
	resp := serveRequest(t, router, http.MethodPost, "/register", "application/json", "", credentials)
	checkStatus(t, resp, http.StatusOK)

	resp = serveRequest(t, router, http.MethodPost, "/login", "application/json", "", credentials)
	checkStatus(t, resp, http.StatusOK)
	token, ok := strings.CutPrefix(resp.Header().Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		t.Fatal("login should return a bearer token")
	}
	resp = serveRequest(t, router, http.MethodGet, "/balance", "", token, "")
	checkStatus(t, resp, http.StatusOK)

	for name, body := range map[string]string{
		"unknown login":    `{"login":"unknown","password":"known-password"}`,
		"wrong password":   `{"login":"alice","password":"wrong-password"}`,
		"empty password":   `{"login":"alice","password":""}`,
		"missing password": `{"login":"alice"}`,
	} {
		t.Run(name, func(t *testing.T) {
			resp := serveRequest(t, router, http.MethodPost, "/login", "application/json", "", body)
			checkStatus(t, resp, http.StatusUnauthorized)
			if resp.Header().Get("Authorization") != "" {
				t.Error("failed login returned an authorization token")
			}
		})
	}
}

func TestOrderRoutes(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	router := service.NewRouter(storage, zap.NewNop().Sugar())
	alice, _ := createAuthenticatedUser(t, storage, "alice")
	bob, _ := createAuthenticatedUser(t, storage, "bob")

	tests := []struct {
		name       string
		mediaType  string
		token      string
		body       string
		wantStatus int
	}{
		{"missing content type", "", alice, "00018", http.StatusBadRequest},
		{"incorrect content type", "application/json", alice, "00018", http.StatusBadRequest},
		{"empty body", "text/plain", alice, "", http.StatusBadRequest},
		{"incorrect checksum", "text/plain", alice, "79927398714", http.StatusUnprocessableEntity},
		{"non-digit", "text/plain", alice, "7992739871x", http.StatusUnprocessableEntity},
		{"new order with leading zeroes", "text/plain; charset=utf-8", alice, "00018", http.StatusAccepted},
		{"duplicate by owner", "text/plain", alice, "00018", http.StatusOK},
		{"duplicate by another user", "text/plain", bob, "00018", http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := serveRequest(t, router, http.MethodPost, "/orders", tt.mediaType, tt.token, tt.body)
			checkStatus(t, resp, tt.wantStatus)
		})
	}

	resp := serveRequest(t, router, http.MethodGet, "/orders", "", alice, "")
	checkStatus(t, resp, http.StatusOK)
	var orders []model.Order
	readJSON(t, resp, &orders)
	if len(orders) != 1 || orders[0].ID != "00018" || orders[0].Status != model.OrderStatusNew || orders[0].CreatedDate.IsZero() {
		t.Errorf("orders = %+v, want one new order numbered 00018 with an upload time", orders)
	}
	resp = serveRequest(t, router, http.MethodGet, "/orders", "", bob, "")
	checkStatus(t, resp, http.StatusNoContent)
}

func TestWithdrawalAndBalanceRoutes(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	router := service.NewRouter(storage, zap.NewNop().Sugar())
	alice, userID := createAuthenticatedUser(t, storage, "alice")
	bob, _ := createAuthenticatedUser(t, storage, "bob")
	if created, err := storage.OrderCreate(t.Context(), "12345678903", userID); !created || err != nil {
		t.Fatalf("create order to accrue points: %t, %v", created, err)
	}
	if err := storage.OrdersUpdate(t.Context(), []model.Order{
		{ID: "12345678903", Status: model.OrderStatusProcessed, Accrual: "10.5"},
	}); err != nil {
		t.Fatal(err)
	}

	resp := serveRequest(t, router, http.MethodGet, "/withdrawals", "", alice, "")
	checkStatus(t, resp, http.StatusNoContent)

	tests := []struct {
		name       string
		token      string
		body       string
		wantStatus int
	}{
		{"malformed JSON", alice, `{"order":`, http.StatusBadRequest},
		{"trailing JSON", alice, `{"order":"00018","sum":1} {}`, http.StatusBadRequest},
		{"missing sum", alice, `{"order":"00018"}`, http.StatusBadRequest},
		{"string sum", alice, `{"order":"00018","sum":"1"}`, http.StatusBadRequest},
		{"negative sum", alice, `{"order":"00018","sum":-1}`, http.StatusBadRequest},
		{"empty order", alice, `{"order":"","sum":1}`, http.StatusUnprocessableEntity},
		{"invalid order", alice, `{"order":"00019","sum":1}`, http.StatusUnprocessableEntity},
		{"insufficient funds", alice, `{"order":"00018","sum":10.51}`, http.StatusPaymentRequired},
		{"success", alice, `{"order":"00018","sum":2.25}`, http.StatusOK},
		{"retry", alice, `{"order":"00018","sum":2.250}`, http.StatusOK},
		{"reuse order", bob, `{"order":"00018","sum":2.25}`, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := serveRequest(t, router, http.MethodPost, "/balance/withdraw", "application/json", tt.token, tt.body)
			checkStatus(t, resp, tt.wantStatus)
		})
	}

	resp = serveRequest(t, router, http.MethodGet, "/withdrawals", "", alice, "")
	checkStatus(t, resp, http.StatusOK)
	var withdrawals []model.Withdrawal
	readJSON(t, resp, &withdrawals)
	if len(withdrawals) != 1 || withdrawals[0].OrderID != "00018" || withdrawals[0].Sum != "2.25" || withdrawals[0].ProcessedAt.IsZero() {
		t.Errorf("withdrawals = %+v, want one 2.25-point withdrawal with a processing time", withdrawals)
	}
	resp = serveRequest(t, router, http.MethodGet, "/withdrawals", "", bob, "")
	checkStatus(t, resp, http.StatusNoContent)

	resp = serveRequest(t, router, http.MethodGet, "/balance", "", alice, "")
	checkStatus(t, resp, http.StatusOK)
	var balance model.Balance
	readJSON(t, resp, &balance)
	if balance.Current != "8.25" || balance.Withdrawn != "2.25" {
		t.Errorf("balance = %+v, want current 8.25 and withdrawn 2.25", balance)
	}
}

func createAuthenticatedUser(t *testing.T, storage *repository.DBStorage, login string) (string, int64) {
	t.Helper()
	user := &model.User{Login: login}
	if err := storage.UserCreate(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	token, err := storage.UserCreateToken(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	return token, user.ID
}

func readJSON(t *testing.T, resp *httptest.ResponseRecorder, value any) {
	t.Helper()
	if got := resp.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if err := json.Unmarshal(resp.Body.Bytes(), value); err != nil {
		t.Fatalf("decode JSON response: %v", err)
	}
}
