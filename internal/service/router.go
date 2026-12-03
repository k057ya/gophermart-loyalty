// Package service собирает HTTP-маршруты и настраивает журналирование сервиса.
package service

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/handler"
	"github.com/k057ya/gophermart-loyalty/internal/middleware"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"go.uber.org/zap"
)

// NewRouter подключает общие промежуточные обработчики и защищает маршруты заказов и баллов.
func NewRouter(storage *repository.DBStorage, log *zap.SugaredLogger) *chi.Mux {
	router := chi.NewRouter()
	router.Use(chimiddleware.StripSlashes)
	router.Use(middleware.Compress(log.Named("gzip")))
	router.Use(middleware.Log(log.Named("http")))

	handlerLog := log.Named("handler")
	// Адаптер передаёт обработчикам общее хранилище и журнал.
	wrap := func(controller func(http.ResponseWriter, *http.Request, *repository.DBStorage, *zap.SugaredLogger)) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			controller(w, req, storage, handlerLog)
		}
	}

	router.Route("/api/user", func(r chi.Router) {
		r.Post("/register", wrap(handler.Register))
		r.Post("/login", wrap(handler.Login))

		r.Group(func(r chi.Router) {
			r.Use(middleware.Auth(storage, log.Named("auth")))
			r.Post("/orders", wrap(handler.Order))
			r.Get("/orders", wrap(handler.OrdersList))

			r.Route("/balance", func(r chi.Router) {
				r.Get("/", wrap(handler.Balance))
				r.Post("/withdraw", wrap(handler.Withdraw))
			})

			r.Get("/withdrawals", wrap(handler.WithdrawalsList))
		})
	})
	return router
}
