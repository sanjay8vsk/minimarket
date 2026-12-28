// This test is in package item_test, because it uses the handler package, which
// itself imports item.
package item_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sanjay8vsk/minimarket/internal/handler"
	"github.com/sanjay8vsk/minimarket/internal/item"
)

// 50 buyers try to buy the same item at the same time, through the real router
// and a real PostgreSQL. Only one of them may get it. The test locks the item
// until all of them are waiting for it, so that they always compete.
func TestBuy_50ConcurrentBuyers(t *testing.T) {
	const buyers = 50
	ctx := context.Background()
	pool := item.NewTestPool(t)
	created, err := item.NewRepository(pool).Create(ctx, item.NewItem{
		SellerID: "550e8400-e29b-41d4-a716-446655440000", Title: "Lamp", Description: "Old", Price: "650.50",
	})
	if err != nil {
		t.Fatal(err)
	}
	router := handler.NewRouter(pool)

	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, "SELECT 1 FROM items WHERE id = $1 FOR UPDATE", created.ID); err != nil {
		t.Fatal(err)
	}

	buyerID := func(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }
	var responses [buyers]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i := range buyers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := strings.NewReader(`{"buyer_id":"` + buyerID(i) + `"}`)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/items/"+created.ID+"/buy", body)
			responses[i] = httptest.NewRecorder()
			router.ServeHTTP(responses[i], req)
		}()
	}
	waitForLocks(t, pool, buyers)
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	var winners []string
	conflicts := 0
	for i, rec := range responses {
		switch rec.Code {
		case http.StatusOK:
			winners = append(winners, buyerID(i))
		case http.StatusConflict:
			conflicts++
		default:
			t.Errorf("buyer %d: status = %d, body %s", i, rec.Code, rec.Body)
		}
	}
	if len(winners) != 1 || conflicts != buyers-1 {
		t.Fatalf("%d buyers got the item and %d got a conflict, want 1 and %d", len(winners), conflicts, buyers-1)
	}

	var status, savedBuyer string
	err = pool.QueryRow(ctx, "SELECT status, buyer_id::text FROM items WHERE id = $1", created.ID).Scan(&status, &savedBuyer)
	if err != nil {
		t.Fatal(err)
	}
	if status != "sold" || savedBuyer != winners[0] {
		t.Errorf("status = %q, buyer = %q, want sold and %q", status, savedBuyer, winners[0])
	}
}

// waitForLocks returns when n connections to the test database are waiting for
// a lock.
func waitForLocks(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	const query = `
    SELECT count(*) FROM pg_stat_activity
    WHERE datname = current_database() AND wait_event_type = 'Lock'`

	waiting := 0
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if err := pool.QueryRow(context.Background(), query).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
	}
	t.Fatalf("%d connections are waiting for a lock, want %d", waiting, n)
}
