// Package handler contains the HTTP layer of the API.
package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sanjay8vsk/minimarket/internal/item"
)

// NewRouter returns the HTTP handler for the API, with the shared middleware
// already set up.
func NewRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()

	// Order matters: Logger uses the request ID set before it, and it
	// wraps Recoverer so that panics are logged as 500 responses.
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", health)
	r.Get("/ready", NewReadyHandler(pool))

	items := item.NewRepository(pool)
	r.Get("/api/v1/items", listItems(items))
	r.Post("/api/v1/items", createItem(items))
	r.Get("/api/v1/items/search", searchItems(items))
	r.Get("/api/v1/items/{id}", getItem(items))
	r.Post("/api/v1/items/{id}/buy", buyItem(items))

	return r
}
