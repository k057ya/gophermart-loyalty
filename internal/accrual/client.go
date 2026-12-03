// Package accrual получает статусы и начисления заказов из внешней системы Accrual.
package accrual

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// Client объединяет настройки фонового опроса Accrual и записи результатов в PostgreSQL.
type Client struct {
	Client      HTTPClient
	Storage     *repository.DBStorage
	Log         *zap.SugaredLogger
	WorkerCount int
}

// HTTPClient отправляет запросы к API Accrual.
type HTTPClient struct {
	*resty.Client
}

// retryPause хранит общий для всех обработчиков срок приостановки запросов.
type retryPause struct {
	mu       sync.Mutex
	resumeAt time.Time
}

// OrderStatus описывает статус расчёта в API Accrual.
type OrderStatus string

type accrualOrderResponse struct {
	Order   string      `json:"order"`
	Status  OrderStatus `json:"status"`
	Accrual any         `json:"accrual"`
}

var (
	errOrderNotRegistered     = errors.New("order not registered in accrual")
	errInvalidAccrualResponse = errors.New("invalid accrual order response")
	errAccrualInternalServer  = errors.New("accrual returned HTTP 500")
	errUnexpectedHTTPStatus   = errors.New("unexpected accrual HTTP status")
)

const (
	accrualStatusRegistered OrderStatus = "REGISTERED"
	accrualStatusInvalid    OrderStatus = "INVALID"
	accrualStatusProcessing OrderStatus = "PROCESSING"
	accrualStatusProcessed  OrderStatus = "PROCESSED"
)

func (p *retryPause) delay(d time.Duration) {
	until := time.Now().Add(d)

	p.mu.Lock()
	defer p.mu.Unlock()

	if until.After(p.resumeAt) {
		p.resumeAt = until
	}
}

func (p *retryPause) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		p.mu.Lock()
		remaining := time.Until(p.resumeAt)
		p.mu.Unlock()

		if remaining <= 0 {
			return nil
		}

		// После ожидания проверяем срок снова, поскольку другой обработчик мог продлить паузу.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(remaining):
		}
	}
}

// NewHTTPClient настраивает базовый URL Accrual и тайм-аут запроса в десять секунд.
func NewHTTPClient(baseURL string) HTTPClient {
	hc := HTTPClient{resty.New().
		SetTimeout(10*time.Second).
		SetHeader("Content-Type", "application/json").
		SetBaseURL(baseURL)}

	return hc
}

func (hc *HTTPClient) requestContext(ctx context.Context, url string) (*resty.Response, error) {
	return hc.R().
		SetContext(ctx).
		Get(url)
}

// FetchOrder запрашивает состояние расчёта по номеру заказа.
func (hc *HTTPClient) FetchOrder(ctx context.Context, orderNumber string) (*resty.Response, error) {
	return hc.requestContext(ctx, "/api/orders/"+orderNumber)
}

// NewClient создаёт клиент с тремя параллельными обработчиками заказов.
func NewClient(hc HTTPClient, storage *repository.DBStorage, log *zap.SugaredLogger) *Client {
	return &Client{
		Client:      hc,
		Storage:     storage,
		Log:         log,
		WorkerCount: 3,
	}
}

// Run запускает фоновый опрос Accrual до отмены контекста.
// При остановке даёт обработчикам до пяти секунд на запись полученных результатов.
func Run(ctx context.Context, c *Client) error {

	var wg sync.WaitGroup
	// Отдельный контекст позволяет сохранить полученные результаты после остановки опроса.
	sendCtx, cancelSend := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelSend()

	ochan := make(chan model.Order)
	wg.Go(func() { c.collector(ctx, ochan) })

	reschan := make(chan model.Order)
	var pause retryPause
	var wrkWg sync.WaitGroup
	for id := range c.WorkerCount {
		wrkWg.Go(func() { c.syncer(ctx, sendCtx, ochan, reschan, &pause, c.Log.Named("client-worker-"+strconv.Itoa(id))) })
	}

	bchan := make(chan []model.Order)
	wg.Go(func() { c.batcher(sendCtx, reschan, bchan) })
	// Закрываем канал после выхода всех обработчиков, чтобы передать последнюю пачку на запись.
	wg.Go(func() {
		wrkWg.Wait()
		close(reschan)
	})

	wg.Go(func() { c.updater(sendCtx, bchan) })

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	<-ctx.Done()

	shutdownTimeout := 5 * time.Second
	timer := time.NewTimer(shutdownTimeout)
	defer timer.Stop()

	select {
	case <-done:
		return nil

	case <-timer.C:
		cancelSend()

		<-done

		return fmt.Errorf(
			"workers were not finished in timeout %s: %w",
			shutdownTimeout,
			context.DeadlineExceeded,
		)
	}
}

// collector выбирает заказы из PostgreSQL и передаёт их обработчикам для опроса Accrual.
// Следующая выборка начинается через секунду после передачи предыдущей.
func (c Client) collector(ctx context.Context, ochan chan model.Order) {

	pollInterval := 1 * time.Second
	defer close(ochan)

	for ctx.Err() == nil {
		for _, order := range c.Storage.OrdersGetForProcessing(ctx) {
			select {
			case <-ctx.Done():
				return
			case ochan <- order:
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(pollInterval):
		}
	}
}

// syncer запрашивает состояние заказов и передаёт успешные результаты для записи.
// При HTTP 429 он устанавливает общую паузу и повторяет запрос для текущего заказа.
func (c Client) syncer(
	ctx context.Context,
	sendCtx context.Context,
	ochan <-chan model.Order,
	reschan chan<- model.Order,
	pause *retryPause,
	log *zap.SugaredLogger) {

	for {
		if err := ctx.Err(); err != nil {
			return
		}

		pause.wait(ctx)

		select {
		case <-ctx.Done():
			return
		case order, ok := <-ochan:
			if !ok {
				return
			}

		loop:
			for {
				if ctx.Err() != nil {
					return
				}

				// Пока обработчик ждал заказ, Accrual мог вернуть 429 на запрос другого обработчика.
				pause.wait(ctx)

				updated, retryAfter, err := c.fetch(ctx, order)
				if err != nil {
					if ctx.Err() != nil {
						return
					}

					message := "error fetching order"
					switch {
					case errors.Is(err, errOrderNotRegistered):
						break loop
					case errors.Is(err, errInvalidAccrualResponse):
						message = "invalid order response from accrual"
					case errors.Is(err, errAccrualInternalServer), errors.Is(err, errUnexpectedHTTPStatus):
						message = "accrual returned an HTTP error"
					}
					log.Warnw(message, "order_id", order.ID, "error", err)
					break loop
				}
				if retryAfter != nil {
					pause.delay(*retryAfter)
					continue loop
				}

				select {
				case <-sendCtx.Done():
					return
				case reschan <- updated:
					break loop
				}

			}
		}
	}

}

// batcher собирает результаты в пачки и отправляет их на запись каждые пять секунд.
// Закрытие входного канала отправляет последнюю непустую пачку.
func (c Client) batcher(ctx context.Context, reschan <-chan model.Order, bchan chan<- []model.Order) {
	defer close(bchan)
	batchTicker := time.NewTicker(5 * time.Second)
	defer batchTicker.Stop()

	var batch []model.Order

	var push = func() {
		if len(batch) != 0 {
			select {
			case <-ctx.Done():
				return
			case bchan <- batch:
				batch = nil
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-batchTicker.C:
			push()
		case order, ok := <-reschan:
			if !ok {
				push()
				return
			}
			batch = append(batch, order)
		}
	}
}

// updater записывает пачки обновлений в PostgreSQL.
func (c Client) updater(ctx context.Context, bchan <-chan []model.Order) {
	for {
		select {
		case <-ctx.Done():
			return
		case batch, ok := <-bchan:
			if !ok {
				return
			}
			err := c.Storage.OrdersUpdate(ctx, batch)
			if err != nil {
				c.Log.Warn("error updating orders", err)
			}
		}
	}
}

// fetch переводит ответ Accrual в локальные поля заказа либо возвращает паузу при HTTP 429.
func (c Client) fetch(ctx context.Context, order model.Order) (model.Order, *time.Duration, error) {
	orderNumber := order.ID
	resp, err := c.Client.FetchOrder(ctx, orderNumber)
	if err != nil {
		return order, nil, err
	}

	switch statusCode := resp.StatusCode(); statusCode {
	case http.StatusOK:
		var remote accrualOrderResponse
		decoder := json.NewDecoder(bytes.NewReader(resp.Body()))
		decoder.UseNumber()
		if err := decoder.Decode(&remote); err != nil {
			return order, nil, fmt.Errorf("%w: decode JSON: %w", errInvalidAccrualResponse, err)
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF {
			return order, nil, fmt.Errorf("%w: expected a single JSON value", errInvalidAccrualResponse)
		}
		if remote.Order != orderNumber {
			return order, nil, fmt.Errorf("%w: got order %q for requested order %q", errInvalidAccrualResponse, remote.Order, orderNumber)
		}
		var amount json.Number
		if remote.Accrual != nil {
			var ok bool
			amount, ok = remote.Accrual.(json.Number)
			if !ok || !repository.AmountFitsNumeric(amount.String()) {
				return order, nil, fmt.Errorf("%w: accrual must be a representable decimal number", errInvalidAccrualResponse)
			}
		}

		switch remote.Status {
		case accrualStatusRegistered:
			order.Status = model.OrderStatusNew
		case accrualStatusProcessing:
			order.Status = model.OrderStatusProcessing
		case accrualStatusInvalid:
			order.Status = model.OrderStatusInvalid
		case accrualStatusProcessed:
			order.Status = model.OrderStatusProcessed
		default:
			return order, nil, fmt.Errorf("%w: unexpected order status %q", errInvalidAccrualResponse, remote.Status)
		}

		order.Accrual = amount
		return order, nil, nil

	case http.StatusTooManyRequests:
		const maxRetryAfter = 24 * time.Hour

		retry := time.Minute
		seconds, err := strconv.ParseUint(resp.Header().Get("Retry-After"), 10, 64)
		if err == nil && seconds > 0 {
			seconds = min(seconds, uint64(maxRetryAfter/time.Second))
			retry = time.Duration(seconds) * time.Second
		}
		return order, &retry, nil

	case http.StatusNoContent:
		return order, nil, errOrderNotRegistered
	case http.StatusInternalServerError:
		return order, nil, errAccrualInternalServer
	default:
		return order, nil, fmt.Errorf("%w: %d", errUnexpectedHTTPStatus, statusCode)
	}
}
