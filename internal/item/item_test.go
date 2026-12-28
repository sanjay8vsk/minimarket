package item

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const testSellerID = "550e8400-e29b-41d4-a716-446655440000"

func newTestRepository(t *testing.T) *Repository {
	t.Helper()
	return NewRepository(NewTestPool(t))
}

// NewTestPool returns a pool for a new, empty schema in the database at
// TEST_DATABASE_URL. The schema is deleted when the test ends. These tests need
// a real PostgreSQL, because it does the filtering, ordering, paging and
// locking. The name is exported for buy_test.go, which is in package item_test.
func NewTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set, skipping PostgreSQL test")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("minimarket_test_%d", time.Now().UnixNano())
	admin, err := pgx.ConnectConfig(ctx, config.ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("delete test schema %s: %v", schema, err)
		}
	})

	// Every connection in the pool starts with this setting. The public schema
	// is left out, so SQL can reach the normal tables only if it names public.
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 52 // buy_test.go uses this many at the same time
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close) // runs before the schema is deleted

	migration, err := os.ReadFile("../../migrations/000001_create_items.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatalf("run migration: %v", err)
	}
	return pool
}

// addItem inserts an item with a chosen ID and time, which Create does not
// allow. The title is also used to recognise the item.
func addItem(t *testing.T, r *Repository, id int, title string, created time.Time, sold bool) {
	t.Helper()
	status, buyerID := "available", any(nil)
	if sold {
		status, buyerID = "sold", testSellerID
	}
	_, err := r.pool.Exec(context.Background(),
		`INSERT INTO items (id, seller_id, buyer_id, title, description, price, status, created_at)
    VALUES ($1, $2, $3, $4, 'Test', 1, $5, $6)`,
		fmt.Sprintf("00000000-0000-0000-0000-%012d", id), testSellerID, buyerID, title, status, created)
	if err != nil {
		t.Fatal(err)
	}
}

func listTitles(t *testing.T, r *Repository, limit, offset int) []string {
	t.Helper()
	items, err := r.List(context.Background(), limit, offset)
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{}
	for _, it := range items {
		titles = append(titles, it.Title)
	}
	return titles
}

func TestList_FilterAndOrder(t *testing.T) {
	r := newTestRepository(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	addItem(t, r, 5, "oldest", start, false)
	addItem(t, r, 1, "newest", start.Add(2*time.Hour), false)
	addItem(t, r, 2, "same time, low ID", start.Add(time.Hour), false)
	addItem(t, r, 3, "same time, high ID", start.Add(time.Hour), false)
	addItem(t, r, 4, "sold", start.Add(3*time.Hour), true)

	got := listTitles(t, r, 100, 0)
	want := []string{"newest", "same time, high ID", "same time, low ID", "oldest"}
	if !slices.Equal(got, want) {
		t.Errorf("titles = %q, want %q", got, want)
	}
}

// All items have the same time, so only the ID keeps the pages in order.
func TestList_Pagination(t *testing.T) {
	r := newTestRepository(t)
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []int{4, 1, 7, 3, 6, 2, 5} {
		addItem(t, r, id, fmt.Sprint(id), created, false)
	}

	tests := []struct {
		limit, offset int
		want          []string
	}{
		{3, 0, []string{"7", "6", "5"}},
		{3, 3, []string{"4", "3", "2"}},
		{3, 6, []string{"1"}},
		{3, 7, []string{}},
		{100, math.MaxInt64, []string{}},
	}
	for _, tt := range tests {
		if got := listTitles(t, r, tt.limit, tt.offset); !slices.Equal(got, tt.want) {
			t.Errorf("limit %d, offset %d: titles = %q, want %q", tt.limit, tt.offset, got, tt.want)
		}
	}
}

func TestList_Empty(t *testing.T) {
	r := newTestRepository(t)
	if got := listTitles(t, r, 20, 0); len(got) != 0 {
		t.Errorf("titles = %q, want none", got)
	}
}

func TestList_CancelledContext(t *testing.T) {
	r := newTestRepository(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.List(ctx, 20, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestCreate(t *testing.T) {
	r := newTestRepository(t)
	in := NewItem{SellerID: testSellerID, Title: "Lamp'); DROP TABLE items; --", Description: "Old", Price: "650.5"}
	got, err := r.Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	if got.ID == "" || got.CreatedAt.IsZero() {
		t.Errorf("ID = %q, CreatedAt = %v, want both set", got.ID, got.CreatedAt)
	}
	want := Item{
		ID: got.ID, SellerID: in.SellerID, Title: in.Title, Description: in.Description,
		Price: "650.50", Status: "available", CreatedAt: got.CreatedAt,
	}
	if got != want {
		t.Errorf("item = %+v, want %+v", got, want)
	}

	listed, err := r.List(context.Background(), 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != got.ID || !listed[0].CreatedAt.Equal(got.CreatedAt) {
		t.Errorf("listed = %+v, want only the created item", listed)
	}
}

// The largest values that the API accepts must fit in the table.
func TestCreate_LargestValues(t *testing.T) {
	r := newTestRepository(t)
	_, err := r.Create(context.Background(), NewItem{
		SellerID:    testSellerID,
		Title:       strings.Repeat("å", 200),
		Description: strings.Repeat("å", 5000),
		Price:       "9999999999.99",
	})
	if err != nil {
		t.Error(err)
	}
}

func TestCreate_DatabaseError(t *testing.T) {
	r := newTestRepository(t)
	_, err := r.Create(context.Background(), NewItem{SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "0"})
	if err == nil {
		t.Error("got no error for a price of 0, want the CHECK rule to refuse it")
	}
}

func TestGet(t *testing.T) {
	r := newTestRepository(t)
	ctx := context.Background()
	want, err := r.Create(ctx, NewItem{SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "650.5"})
	if err != nil {
		t.Fatal(err)
	}
	addItem(t, r, 1, "another item", time.Now(), false)

	// PostgreSQL ignores the case of a UUID.
	for _, id := range []string{want.ID, strings.ToUpper(want.ID)} {
		got, err := r.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !got.CreatedAt.Equal(want.CreatedAt) {
			t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
		}
		got.CreatedAt = want.CreatedAt // the times are equal, so compare the rest
		if got != want {
			t.Errorf("item = %+v, want %+v", got, want)
		}
		if got.Price != "650.50" {
			t.Errorf("Price = %q, want 650.50", got.Price)
		}
	}
}

func TestGet_Sold(t *testing.T) {
	r := newTestRepository(t)
	addItem(t, r, 1, "sold item", time.Now(), true)

	got, err := r.Get(context.Background(), "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "sold item" || got.Status != "sold" {
		t.Errorf("item = %+v, want the sold item", got)
	}
}

func TestGet_NotFound(t *testing.T) {
	r := newTestRepository(t)
	addItem(t, r, 1, "another item", time.Now(), false)

	got, err := r.Get(context.Background(), "00000000-0000-0000-0000-000000000002")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
	if got != (Item{}) {
		t.Errorf("item = %+v, want an empty item", got)
	}
}

func TestGet_CancelledContext(t *testing.T) {
	r := newTestRepository(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Get(ctx, testSellerID); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

// A real database error must not look like a missing item.
func TestGet_DatabaseError(t *testing.T) {
	r := newTestRepository(t)
	if _, err := r.pool.Exec(context.Background(), "DROP TABLE items"); err != nil {
		t.Fatal(err)
	}
	_, err := r.Get(context.Background(), testSellerID)
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want a database error", err)
	}
}

func searchTitles(t *testing.T, r *Repository, text string, limit, offset int) []string {
	t.Helper()
	items, err := r.Search(context.Background(), text, limit, offset)
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{}
	for _, it := range items {
		titles = append(titles, it.Title)
	}
	return titles
}

func TestSearch_Matching(t *testing.T) {
	r := newTestRepository(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, title := range []string{
		"iPhone 15", "Phone case", "Old PHONE", "Lamp", "SÄNG 90 cm",
		"100% wool", "100 kr coin", "a_b cable", "aXb cable", `back\slash`,
	} {
		addItem(t, r, i+1, title, start.Add(time.Duration(i)*time.Hour), false)
	}
	addItem(t, r, 99, "Sold phone", start.Add(99*time.Hour), true)

	tests := []struct {
		name, text string
		want       []string
	}{
		{"start, middle and end of the title, newest first", "phone", []string{"Old PHONE", "Phone case", "iPhone 15"}},
		{"upper case", "PHONE", []string{"Old PHONE", "Phone case", "iPhone 15"}},
		{"part of two words", "one c", []string{"Phone case"}},
		{"Swedish letters", "säng", []string{"SÄNG 90 cm"}},
		{"percent sign", "100%", []string{"100% wool"}},
		{"only a percent sign", "%", []string{"100% wool"}},
		{"underscore", "a_b", []string{"a_b cable"}},
		{"backslash", `k\s`, []string{`back\slash`}},
		{"SQL", "'; DROP TABLE items; --", []string{}},
		{"text that is only in the description", "test", []string{}},
		{"no match", "bicycle", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := searchTitles(t, r, tt.text, 100, 0); !slices.Equal(got, tt.want) {
				t.Errorf("titles = %q, want %q", got, tt.want)
			}
		})
	}
}

// All items have the same time, so only the ID keeps the pages in order.
func TestSearch_Pagination(t *testing.T) {
	r := newTestRepository(t)
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []int{4, 1, 5, 3, 2} {
		addItem(t, r, id, fmt.Sprintf("phone %d", id), created, false)
		addItem(t, r, id+10, "lamp", created, false)
	}

	tests := []struct {
		limit, offset int
		want          []string
	}{
		{2, 0, []string{"phone 5", "phone 4"}},
		{2, 2, []string{"phone 3", "phone 2"}},
		{2, 4, []string{"phone 1"}},
		{2, 5, []string{}},
		{100, math.MaxInt64, []string{}},
	}
	for _, tt := range tests {
		if got := searchTitles(t, r, "phone", tt.limit, tt.offset); !slices.Equal(got, tt.want) {
			t.Errorf("limit %d, offset %d: titles = %q, want %q", tt.limit, tt.offset, got, tt.want)
		}
	}
}

func TestSearch_CancelledContext(t *testing.T) {
	r := newTestRepository(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Search(ctx, "phone", 20, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestSearch_DatabaseError(t *testing.T) {
	r := newTestRepository(t)
	if _, err := r.pool.Exec(context.Background(), "DROP TABLE items"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Search(context.Background(), "phone", 20, 0); err == nil {
		t.Error("got no error, want a database error")
	}
}

const (
	testItemID   = "00000000-0000-0000-0000-000000000001" // addItem with ID 1
	testBuyerID  = "11111111-2222-4333-8444-555555555555"
	otherBuyerID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
)

// checkSale reads the row directly, because Item has no buyer. An empty
// wantBuyer means that the item has no buyer.
func checkSale(t *testing.T, r *Repository, id, wantStatus, wantBuyer string) {
	t.Helper()
	var status, buyer string
	err := r.pool.QueryRow(context.Background(),
		"SELECT status, COALESCE(buyer_id::text, '') FROM items WHERE id = $1", id).Scan(&status, &buyer)
	if err != nil {
		t.Fatal(err)
	}
	if status != wantStatus || buyer != wantBuyer {
		t.Errorf("item %s: status = %q, buyer = %q, want %q, %q", id, status, buyer, wantStatus, wantBuyer)
	}
}

func TestBuy(t *testing.T) {
	r := newTestRepository(t)
	ctx := context.Background()
	want, err := r.Create(ctx, NewItem{SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "650.5"})
	if err != nil {
		t.Fatal(err)
	}
	addItem(t, r, 1, "another item", time.Now(), false)

	got, err := r.Buy(ctx, want.ID, testBuyerID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	got.CreatedAt = want.CreatedAt // the times are equal, so compare the rest
	want.Status = "sold"
	if got != want {
		t.Errorf("item = %+v, want %+v", got, want)
	}
	checkSale(t, r, want.ID, "sold", testBuyerID)
	checkSale(t, r, testItemID, "available", "")
}

func TestBuy_AlreadySold(t *testing.T) {
	r := newTestRepository(t)
	addItem(t, r, 1, "item", time.Now(), false)
	if _, err := r.Buy(context.Background(), testItemID, testBuyerID); err != nil {
		t.Fatal(err)
	}

	// The same buyer and the seller get the same answer as anyone else.
	for _, buyer := range []string{otherBuyerID, testBuyerID, testSellerID} {
		got, err := r.Buy(context.Background(), testItemID, buyer)
		if !errors.Is(err, ErrAlreadySold) {
			t.Errorf("buyer %s: error = %v, want ErrAlreadySold", buyer, err)
		}
		if got != (Item{}) {
			t.Errorf("buyer %s: item = %+v, want an empty item", buyer, got)
		}
	}
	checkSale(t, r, testItemID, "sold", testBuyerID)
}

func TestBuy_OwnItem(t *testing.T) {
	r := newTestRepository(t)
	addItem(t, r, 1, "item", time.Now(), false)

	// PostgreSQL ignores the case of a UUID.
	for _, buyer := range []string{testSellerID, strings.ToUpper(testSellerID)} {
		if _, err := r.Buy(context.Background(), testItemID, buyer); !errors.Is(err, ErrOwnItem) {
			t.Errorf("buyer %s: error = %v, want ErrOwnItem", buyer, err)
		}
	}
	checkSale(t, r, testItemID, "available", "")
}

func TestBuy_NotFound(t *testing.T) {
	r := newTestRepository(t)
	if _, err := r.Buy(context.Background(), testItemID, testBuyerID); !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

// A buyer who gives up while waiting for the lock must not buy the item, and
// must not stop the next buyer.
func TestBuy_CancelledWhileWaiting(t *testing.T) {
	r := newTestRepository(t)
	addItem(t, r, 1, "item", time.Now(), false)

	tx, err := r.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(context.Background(), "SELECT 1 FROM items FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := r.Buy(ctx, testItemID, testBuyerID); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkSale(t, r, testItemID, "available", "")

	if _, err := r.Buy(context.Background(), testItemID, otherBuyerID); err != nil {
		t.Errorf("next buyer: %v", err)
	}
	checkSale(t, r, testItemID, "sold", otherBuyerID)
}

// A real database error must not look like one of the known errors.
func TestBuy_DatabaseError(t *testing.T) {
	r := newTestRepository(t)
	if _, err := r.pool.Exec(context.Background(), "DROP TABLE items"); err != nil {
		t.Fatal(err)
	}
	_, err := r.Buy(context.Background(), testItemID, testBuyerID)
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrAlreadySold) || errors.Is(err, ErrOwnItem) {
		t.Errorf("error = %v, want a database error", err)
	}
}
