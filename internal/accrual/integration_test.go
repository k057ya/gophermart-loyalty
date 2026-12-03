//go:build integration

package accrual_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/k057ya/gophermart-loyalty/internal/accrual"
	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"github.com/k057ya/gophermart-loyalty/internal/service"
	"github.com/k057ya/gophermart-loyalty/internal/testutil"
	"go.uber.org/zap"
)

func TestIntegrationAccrualWithBundledService(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	upstreamURL := startBundledAccrual(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	const number = "79927398713"
	upstream := integrationAPI{
		ctx:     ctx,
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: upstreamURL,
	}
	upstream.request(t, http.MethodPost, "/api/goods", "application/json",
		`{"match":"Integration coffee","reward":5,"reward_type":"pt"}`, http.StatusOK, nil)
	upstream.request(t, http.MethodPost, "/api/orders", "application/json",
		fmt.Sprintf(`{"order":%q,"goods":[{"description":"Integration coffee","price":20}]}`, number),
		http.StatusAccepted, nil)

	app := startIntegrationAPI(t, ctx, storage)
	app.request(t, http.MethodPost, "/api/user/orders", "text/plain", number, http.StatusAccepted, nil)
	app.checkBalance(t, "0", "0")
	startIntegrationWorker(t, storage, upstream.baseURL)

	order := app.waitForOrder(t, number, model.OrderStatusProcessed)
	if order.Accrual != "5" || order.CreatedDate.IsZero() {
		t.Fatalf("processed order = %+v, want accrual 5 and an upload time", order)
	}
	var storedStatus model.OrderStatus
	var storedAccrual json.Number
	err := db.QueryRowContext(ctx, "SELECT status, accrual FROM orders WHERE id = $1", number).Scan(&storedStatus, &storedAccrual)
	if err != nil || storedStatus != model.OrderStatusProcessed || storedAccrual != "5" {
		t.Fatalf("stored order status = %q, accrual = %q, error = %v", storedStatus, storedAccrual, err)
	}
	app.checkBalance(t, "5", "0")

	app.request(t, http.MethodPost, "/api/user/balance/withdraw", "application/json",
		`{"order":"12345678903","sum":2.25}`, http.StatusOK, nil)
	app.checkBalance(t, "2.75", "2.25")
	var withdrawals []model.Withdrawal
	app.request(t, http.MethodGet, "/api/user/withdrawals", "", "", http.StatusOK, &withdrawals)
	if len(withdrawals) != 1 || withdrawals[0].OrderID != "12345678903" || withdrawals[0].Sum != "2.25" {
		t.Fatalf("withdrawals = %+v, want one withdrawal of 2.25 for order 12345678903", withdrawals)
	}
}

func TestIntegrationAccrualPreservesExactBalance(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	const preciseAmount = "0.123456789012345678901"
	amounts := map[string]string{
		"79927398713": "0.1",
		"12345678903": "2e-1",
		"00042":       "0.00",
		"00018":       preciseAmount,
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number, found := strings.CutPrefix(r.URL.Path, "/api/orders/")
		amount, known := amounts[number]
		if r.Method != http.MethodGet || !found || !known {
			t.Errorf("unexpected Accrual request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"order":%q,"status":"PROCESSED","accrual":%s}`, number, amount)
	}))
	t.Cleanup(upstream.Close)

	app := startIntegrationAPI(t, ctx, storage)
	for _, number := range []string{"79927398713", "12345678903", "00042"} {
		app.request(t, http.MethodPost, "/api/user/orders", "text/plain", number, http.StatusAccepted, nil)
	}
	startIntegrationWorker(t, storage, upstream.URL)
	for number, amount := range map[string]json.Number{"79927398713": "0.1", "12345678903": "0.2", "00042": ""} {
		order := app.waitForOrder(t, number, model.OrderStatusProcessed)
		if order.Accrual != amount {
			t.Errorf("order %s accrual = %q, want %q", number, order.Accrual, amount)
		}
	}
	app.checkBalance(t, "0.3", "0")
	app.request(t, http.MethodPost, "/api/user/balance/withdraw", "application/json",
		`{"order":"00026","sum":0.30000000000000000001}`, http.StatusPaymentRequired, nil)
	app.request(t, http.MethodPost, "/api/user/balance/withdraw", "application/json",
		`{"order":"00026","sum":0.3}`, http.StatusOK, nil)
	app.checkBalance(t, "0", "0.3")

	app.request(t, http.MethodPost, "/api/user/orders", "text/plain", "00018", http.StatusAccepted, nil)
	order := app.waitForOrder(t, "00018", model.OrderStatusProcessed)
	if order.Accrual != preciseAmount {
		t.Errorf("order accrual = %q, want %q", order.Accrual, preciseAmount)
	}
	app.checkBalance(t, preciseAmount, "0.3")
	app.request(t, http.MethodPost, "/api/user/balance/withdraw", "application/json",
		`{"order":"00034","sum":0.123456789012345678902}`, http.StatusPaymentRequired, nil)
	app.request(t, http.MethodPost, "/api/user/balance/withdraw", "application/json",
		`{"order":"00034","sum":0.123456789012345678901}`, http.StatusOK, nil)
	app.checkBalance(t, "0", "0.423456789012345678901")
}

func TestIntegrationAccrualRetriesAndProcessesOrder(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	const number = "12345678903"
	var calls atomic.Int32
	var invalidateOrder atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/orders/"+number {
			t.Errorf("unexpected Accrual request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusNoContent)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
		case 3:
			// Ответ содержит чужой номер заказа. Начисление по нему должно быть отклонено.
			_, _ = io.WriteString(w, `{"order":"79927398713","status":"PROCESSED","accrual":100}`)
		case 4:
			_, _ = fmt.Fprintf(w, `{"order":%q,"status":"PROCESSED","accrual":1e131072}`, number)
		default:
			status := "PROCESSING"
			if invalidateOrder.Load() {
				status = "INVALID"
			}
			_, _ = fmt.Fprintf(w, `{"order":%q,"status":%q}`, number, status)
		}
	}))
	t.Cleanup(upstream.Close)

	app := startIntegrationAPI(t, ctx, storage)
	app.request(t, http.MethodPost, "/api/user/orders", "text/plain", number, http.StatusAccepted, nil)
	app.waitForOrder(t, number, model.OrderStatusNew)
	startIntegrationWorker(t, storage, upstream.URL)

	app.waitForOrder(t, number, model.OrderStatusProcessing)
	app.checkBalance(t, "0", "0")

	invalidateOrder.Store(true)
	order := app.waitForOrder(t, number, model.OrderStatusInvalid)
	if order.Accrual != "" {
		t.Errorf("invalid order accrual = %q, want no accrual", order.Accrual)
	}
	app.checkBalance(t, "0", "0")
}

func startIntegrationWorker(t *testing.T, storage *repository.DBStorage, upstreamURL string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	worker := accrual.NewClient(accrual.NewHTTPClient(upstreamURL), storage, zap.NewNop().Sugar())
	done := make(chan error, 1)
	go func() { done <- accrual.Run(ctx, worker) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("stop Accrual worker: %v", err)
			}
		case <-time.After(6 * time.Second):
			t.Error("Accrual worker did not shut down")
		}
	})
}

type integrationAPI struct {
	ctx           context.Context
	client        *http.Client
	baseURL       string
	authorization string
}

func startIntegrationAPI(t *testing.T, ctx context.Context, storage *repository.DBStorage) integrationAPI {
	t.Helper()
	server := httptest.NewServer(service.NewRouter(storage, zap.NewNop().Sugar()))
	t.Cleanup(server.Close)
	api := integrationAPI{ctx: ctx, client: server.Client(), baseURL: server.URL}
	headers := api.request(t, http.MethodPost, "/api/user/register", "application/json",
		`{"login":"integration-user","password":"test-password"}`, http.StatusOK, nil)
	api.authorization = headers.Get("Authorization")
	if token, ok := strings.CutPrefix(api.authorization, "Bearer "); !ok || token == "" {
		t.Fatal("registration did not return a bearer token")
	}
	return api
}

func (api integrationAPI) request(t *testing.T, method, path, contentType, body string, wantStatus int, result any) http.Header {
	t.Helper()
	req, err := http.NewRequestWithContext(api.ctx, method, api.baseURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if api.authorization != "" {
		req.Header.Set("Authorization", api.authorization)
	}
	resp, err := api.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		t.Fatalf("%s %s: status = %d, want %d (body: %q)", method, path, resp.StatusCode, wantStatus, message)
	}
	if result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			t.Fatalf("%s %s: decode response: %v", method, path, err)
		}
	}
	return resp.Header
}

func (api integrationAPI) waitForOrder(t *testing.T, number string, want model.OrderStatus) model.Order {
	t.Helper()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	var found model.Order
	for {
		var orders []model.Order
		api.request(t, http.MethodGet, "/api/user/orders", "", "", http.StatusOK, &orders)
		for _, order := range orders {
			if order.ID == number {
				found = order
				break
			}
		}
		if found.Status == want {
			return found
		}
		if found.Status == model.OrderStatusProcessed || found.Status == model.OrderStatusInvalid {
			t.Fatalf("order %s reached terminal status %q, want %q", number, found.Status, want)
		}
		select {
		case <-api.ctx.Done():
			t.Fatalf("order %s status = %q, want %q: %v", number, found.Status, want, api.ctx.Err())
		case <-poll.C:
		}
	}
}

func (api integrationAPI) checkBalance(t *testing.T, wantCurrent, wantWithdrawn string) {
	t.Helper()
	var balance model.Balance
	api.request(t, http.MethodGet, "/api/user/balance", "", "", http.StatusOK, &balance)
	for _, field := range []struct {
		name, got, want string
	}{
		{"current", balance.Current.String(), wantCurrent},
		{"withdrawn", balance.Withdrawn.String(), wantWithdrawn},
	} {
		got, gotOK := new(big.Rat).SetString(field.got)
		want, wantOK := new(big.Rat).SetString(field.want)
		if !gotOK || !wantOK || got.Cmp(want) != 0 {
			t.Errorf("balance %s = %q, want %q", field.name, field.got, field.want)
		}
	}
}
