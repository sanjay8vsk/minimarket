package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeDB stands in for the connection pool. Ping returns err.
type fakeDB struct {
	err error
}

func (f fakeDB) Ping(context.Context) error {
	return f.err
}

func checkReady(t *testing.T, h http.Handler, wantCode int, wantBody string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != wantCode {
		t.Errorf("status = %d, want %d", rec.Code, wantCode)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	if got := rec.Body.String(); got != wantBody {
		t.Errorf("body = %q, want %q", got, wantBody)
	}
}

func TestReady_DatabaseAvailable(t *testing.T) {
	checkReady(t, ready(fakeDB{}), http.StatusOK, `{"status":"ready"}`)
}

func TestReady_DatabaseUnavailable(t *testing.T) {
	db := fakeDB{err: errors.New("connection refused")}
	checkReady(t, ready(db), http.StatusServiceUnavailable, `{"status":"not ready"}`)
}

// This test uses the full router and a real pool. Nothing listens on port 1,
// so the pool cannot connect and no database is needed.
func TestReadyRoute_DatabaseUnavailable(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://127.0.0.1:1/test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	checkReady(t, NewRouter(pool), http.StatusServiceUnavailable, `{"status":"not ready"}`)
}
