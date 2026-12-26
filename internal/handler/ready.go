package handler

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// pinger is the one pool method that ready needs. It lets the tests run
// without a real database.
type pinger interface {
	Ping(ctx context.Context) error
}

// NewReadyHandler returns a handler that reports whether the API can reach
// PostgreSQL.
func NewReadyHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return ready(pool)
}

func ready(db pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		// Do not hang if the database host does not answer.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"status":"not ready"}`)
			return
		}

		io.WriteString(w, `{"status":"ready"}`)
	}
}
