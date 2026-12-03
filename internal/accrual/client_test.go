package accrual

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/k057ya/gophermart-loyalty/internal/model"
	"go.uber.org/zap"
)

func TestSyncerRetriesAfterRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const orderNumber = "12345678903"
		const retryAfter = 2 * time.Second

		var requests atomic.Int32
		httpClient := NewHTTPClient("http://accrual.test")
		httpClient.SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.URL.Path != "/api/orders/"+orderNumber {
				t.Errorf("unexpected Accrual request %s %s", req.Method, req.URL.Path)
			}
			if requests.Add(1) == 1 {
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Header:     http.Header{"Retry-After": {"2"}},
					Body:       http.NoBody,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"order":"` + orderNumber + `","status":"PROCESSED","accrual":0.25}`)),
			}, nil
		}))

		log := zap.NewNop().Sugar()
		worker := NewClient(httpClient, nil, log)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		orders := make(chan model.Order, 1)
		orders <- model.Order{ID: orderNumber}
		close(orders)
		updates := make(chan model.Order, 1)
		go worker.syncer(ctx, ctx, orders, updates, &retryPause{}, log)

		synctest.Wait()
		if got := requests.Load(); got != 1 {
			t.Fatalf("requests before advancing time = %d, want 1", got)
		}

		time.Sleep(retryAfter - time.Nanosecond)
		synctest.Wait()
		if got := requests.Load(); got != 1 {
			t.Fatalf("requests before Retry-After elapsed = %d, want 1", got)
		}

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if got := requests.Load(); got != 2 {
			t.Fatalf("requests at Retry-After deadline = %d, want 2", got)
		}
		select {
		case order := <-updates:
			if order.ID != orderNumber || order.Status != model.OrderStatusProcessed || order.Accrual != "0.25" {
				t.Errorf("order after retry = %+v, want order %s processed with 0.25 points", order, orderNumber)
			}
		default:
			t.Fatal("retry produced no order update")
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
