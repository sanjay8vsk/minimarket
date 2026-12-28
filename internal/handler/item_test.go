package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sanjay8vsk/minimarket/internal/item"
)

const (
	testSellerID = "550e8400-e29b-41d4-a716-446655440000"
	testItemID   = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
)

// fakeItems stands in for item.Repository and records what it was given.
type fakeItems struct {
	err   error
	calls int
	got   item.NewItem

	list          []item.Item
	ctx           context.Context
	limit, offset int

	found item.Item
	id    string
	text  string
	buyer string
}

func (f *fakeItems) Create(_ context.Context, in item.NewItem) (item.Item, error) {
	f.calls++
	f.got = in
	if f.err != nil {
		return item.Item{}, f.err
	}
	return item.Item{
		ID:          "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		SellerID:    in.SellerID,
		Title:       in.Title,
		Description: in.Description,
		Price:       in.Price,
		Status:      "available",
		CreatedAt:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}, nil
}

// itemBody returns a valid request body with one field changed. A nil value
// removes the field.
func itemBody(t *testing.T, field string, value any) string {
	t.Helper()
	body := map[string]any{
		"seller_id":   testSellerID,
		"title":       "MacBook Air M2",
		"description": "Good condition",
		"price":       "650.00",
	}
	if value == nil {
		delete(body, field)
	} else {
		body[field] = value
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func postItem(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/items", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCreateItem_Success(t *testing.T) {
	items := &fakeItems{}
	rec := postItem(createItem(items), itemBody(t, "title", "  MacBook Air M2  "))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body %s", rec.Code, http.StatusCreated, rec.Body)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	want := `{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7",` +
		`"seller_id":"550e8400-e29b-41d4-a716-446655440000",` +
		`"title":"MacBook Air M2","description":"Good condition","price":"650.00",` +
		`"status":"available","created_at":"2026-01-02T03:04:05Z"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
	if items.got.Title != "MacBook Air M2" {
		t.Errorf("saved title = %q, want it trimmed", items.got.Title)
	}
}

func TestCreateItem_ValidLimits(t *testing.T) {
	tests := []struct{ name, field, value string }{
		{"200 characters", "title", strings.Repeat("å", 200)},
		{"5000 character description", "description", strings.Repeat("å", 5000)},
		{"smallest price", "price", "0.01"},
		{"largest price", "price", "9999999999.99"},
		{"whole price", "price", "650"},
		{"one decimal", "price", "650.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postItem(createItem(&fakeItems{}), itemBody(t, tt.field, tt.value))
			if rec.Code != http.StatusCreated {
				t.Errorf("status = %d, want %d, body %s", rec.Code, http.StatusCreated, rec.Body)
			}
		})
	}
}

func TestCreateItem_InvalidInput(t *testing.T) {
	valid := itemBody(t, "title", "Lamp")
	tests := []struct{ name, body, wantError string }{
		{"missing seller", itemBody(t, "seller_id", nil), "seller_id is required"},
		{"invalid seller UUID", itemBody(t, "seller_id", "not-a-uuid"), "seller_id must be a valid UUID"},
		{"missing title", itemBody(t, "title", nil), "title is required"},
		{"blank title", itemBody(t, "title", "   "), "title is required"},
		{"title too long", itemBody(t, "title", strings.Repeat("a", 201)), "title must not be longer"},
		{"missing description", itemBody(t, "description", nil), "description is required"},
		{"blank description", itemBody(t, "description", " \n "), "description is required"},
		{"description too long", itemBody(t, "description", strings.Repeat("å", 5001)), "description must not be longer"},
		{"null character", itemBody(t, "description", "a\x00b"), "null character"},
		{"missing price", itemBody(t, "price", nil), "price is required"},
		{"zero price", itemBody(t, "price", "0.00"), "price must be"},
		{"negative price", itemBody(t, "price", "-5.00"), "price must be"},
		{"price is text", itemBody(t, "price", "cheap"), "price must be"},
		{"price with exponent", itemBody(t, "price", "1e3"), "price must be"},
		{"price without decimals", itemBody(t, "price", "650."), "price must be"},
		{"three decimal places", itemBody(t, "price", "1.999"), "price must be"},
		{"price too large", itemBody(t, "price", "10000000000"), "price must be"},
		{"price is a JSON number", itemBody(t, "price", 650), "price has the wrong JSON type"},
		{"empty body", "", "valid JSON object"},
		{"malformed JSON", `{"title": `, "valid JSON object"},
		{"JSON array", `[]`, "valid JSON object"},
		{"second JSON value", valid + ` {}`, "valid JSON object"},
		{"text after JSON", valid + ` x`, "valid JSON object"},
		{"unknown field", itemBody(t, "colour", "red"), `unknown field "colour"`},
		{"status from client", itemBody(t, "status", "sold"), `unknown field "status"`},
		{"body too large", itemBody(t, "description", strings.Repeat("a", maxBodyBytes)), "larger than 1 MB"},
		{"too large after JSON", valid + strings.Repeat(" ", maxBodyBytes), "larger than 1 MB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := &fakeItems{}
			rec := postItem(createItem(items), tt.body)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			var resp struct{ Error string }
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("body is not JSON: %v", err)
			}
			if !strings.Contains(resp.Error, tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", resp.Error, tt.wantError)
			}
			if items.calls != 0 {
				t.Error("invalid input reached the repository")
			}
		})
	}
}

func TestCreateItem_DatabaseFailure(t *testing.T) {
	items := &fakeItems{err: errors.New("secret database detail")}
	rec := postItem(createItem(items), itemBody(t, "title", "Lamp"))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"internal server error"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

// Invalid input never reaches the database, so this can use a nil pool.
func TestCreateItemRoute(t *testing.T) {
	rec := postItem(NewRouter(nil), `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func (f *fakeItems) List(ctx context.Context, limit, offset int) ([]item.Item, error) {
	f.calls++
	f.ctx, f.limit, f.offset = ctx, limit, offset
	return f.list, f.err
}

func getItems(h http.Handler, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items"+query, nil))
	return rec
}

func TestListItems_Page(t *testing.T) {
	tests := []struct {
		query                 string
		wantLimit, wantOffset int
	}{
		{"", 20, 0},
		{"?limit=1", 1, 0},
		{"?limit=100", 100, 0},
		{"?offset=0", 20, 0},
		{"?offset=40", 20, 40},
		{"?limit=5&offset=10", 5, 10},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			items := &fakeItems{}
			rec := getItems(listItems(items), tt.query)

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d, body %s", rec.Code, http.StatusOK, rec.Body)
			}
			if items.limit != tt.wantLimit || items.offset != tt.wantOffset {
				t.Errorf("limit, offset = %d, %d, want %d, %d", items.limit, items.offset, tt.wantLimit, tt.wantOffset)
			}
		})
	}
}

func TestListItems_InvalidPage(t *testing.T) {
	tests := []struct{ query, wantError string }{
		{"?limit=0", "limit must be"},
		{"?limit=-1", "limit must be"},
		{"?limit=101", "limit must be"},
		{"?limit=", "limit must be"},
		{"?limit=ten", "limit must be"},
		{"?limit=1.5", "limit must be"},
		{"?limit=%2B5", "limit must be"},
		{"?limit=99999999999999999999", "limit must be"},
		{"?limit=5&limit=6", "limit must be"},
		{"?offset=-1", "offset must be"},
		{"?offset=", "offset must be"},
		{"?offset=abc", "offset must be"},
		{"?offset=99999999999999999999", "offset must be"},
		{"?limit=%zz", "query string is not valid"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			items := &fakeItems{}
			rec := getItems(listItems(items), tt.query)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if !strings.Contains(rec.Body.String(), tt.wantError) {
				t.Errorf("body = %s, want it to contain %q", rec.Body, tt.wantError)
			}
			if items.calls != 0 {
				t.Error("invalid input reached the repository")
			}
		})
	}
}

func TestListItems_Response(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	items := &fakeItems{list: []item.Item{
		{ID: "b", SellerID: "s", Title: "Lamp", Description: "Old", Price: "5.00", Status: "available", CreatedAt: created},
		{ID: "a", SellerID: "s", Title: "Bike", Description: "Red", Price: "90.50", Status: "available", CreatedAt: created},
	}}
	rec := getItems(listItems(items), "")

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	want := `[{"id":"b","seller_id":"s","title":"Lamp","description":"Old","price":"5.00",` +
		`"status":"available","created_at":"2026-01-02T03:04:05Z"},` +
		`{"id":"a","seller_id":"s","title":"Bike","description":"Red","price":"90.50",` +
		`"status":"available","created_at":"2026-01-02T03:04:05Z"}]`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
}

func TestListItems_Empty(t *testing.T) {
	rec := getItems(listItems(&fakeItems{list: nil}), "")

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("body = %s, want []", got)
	}
}

func TestListItems_DatabaseFailure(t *testing.T) {
	rec := getItems(listItems(&fakeItems{err: errors.New("secret database detail")}), "")

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"internal server error"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestListItems_PassesRequestContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := &fakeItems{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/items", nil).WithContext(ctx)
	listItems(items).ServeHTTP(httptest.NewRecorder(), req)

	if items.ctx == nil || items.ctx.Err() == nil {
		t.Error("the repository did not get the request context")
	}
}

// Invalid input never reaches the database, so this can use a nil pool.
func TestListItemsRoute(t *testing.T) {
	rec := getItems(NewRouter(nil), "?limit=0")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func (f *fakeItems) Get(ctx context.Context, id string) (item.Item, error) {
	f.calls++
	f.ctx, f.id = ctx, id
	return f.found, f.err
}

// getItemByID sends the request through a router, because Chi reads the ID
// from the path.
func getItemByID(ctx context.Context, items itemGetter, id string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get("/api/v1/items/{id}", getItem(items))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items/"+id, nil).WithContext(ctx))
	return rec
}

func TestGetItem_Found(t *testing.T) {
	for _, status := range []string{"available", "sold"} {
		t.Run(status, func(t *testing.T) {
			items := &fakeItems{found: item.Item{
				ID: testItemID, SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "650.50",
				Status: status, CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			}}
			rec := getItemByID(context.Background(), items, testItemID)

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
				t.Errorf("Content-Type = %q, want %q", got, want)
			}
			want := `{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7",` +
				`"seller_id":"550e8400-e29b-41d4-a716-446655440000",` +
				`"title":"Lamp","description":"Old","price":"650.50",` +
				`"status":"` + status + `","created_at":"2026-01-02T03:04:05Z"}`
			if got := strings.TrimSpace(rec.Body.String()); got != want {
				t.Errorf("body = %s\nwant   %s", got, want)
			}
			if items.id != testItemID {
				t.Errorf("ID given to the repository = %q, want %q", items.id, testItemID)
			}
		})
	}
}

func TestGetItem_UppercaseID(t *testing.T) {
	rec := getItemByID(context.Background(), &fakeItems{}, strings.ToUpper(testItemID))
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d, body %s", rec.Code, http.StatusOK, rec.Body)
	}
}

func TestGetItem_InvalidID(t *testing.T) {
	tests := []struct{ name, id string }{
		{"text", "abc"},
		{"number", "1"},
		{"no dashes", strings.ReplaceAll(testItemID, "-", "")},
		{"too short", testItemID[:35]},
		{"too long", testItemID + "0"},
		{"not hexadecimal", "z" + testItemID[1:]},
		{"braces", "%7B" + testItemID + "%7D"},
		{"newline at the end", testItemID + "%0A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := &fakeItems{}
			rec := getItemByID(context.Background(), items, tt.id)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"id must be a valid UUID"}`; got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
			if items.calls != 0 {
				t.Error("invalid ID reached the repository")
			}
		})
	}
}

func TestGetItem_Errors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{"not found", item.ErrNotFound, http.StatusNotFound, `{"error":"item not found"}`},
		{"database failure", errors.New("secret database detail"), http.StatusInternalServerError, `{"error":"internal server error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getItemByID(context.Background(), &fakeItems{err: tt.err}, testItemID)

			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
				t.Errorf("Content-Type = %q, want %q", got, want)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestGetItem_PassesRequestContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := &fakeItems{}
	getItemByID(ctx, items, testItemID)

	if items.ctx == nil || items.ctx.Err() == nil {
		t.Error("the repository did not get the request context")
	}
}

// An invalid ID never reaches the database, so this can use a nil pool.
func TestGetItemRoute(t *testing.T) {
	rec := getItems(NewRouter(nil), "/abc")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func (f *fakeItems) Search(ctx context.Context, text string, limit, offset int) ([]item.Item, error) {
	f.calls++
	f.ctx, f.text, f.limit, f.offset = ctx, text, limit, offset
	return f.list, f.err
}

func TestSearchItems_Query(t *testing.T) {
	tests := []struct {
		name, query           string
		wantText              string
		wantLimit, wantOffset int
	}{
		{"defaults", "?q=phone", "phone", 20, 0},
		{"page", "?q=phone&limit=5&offset=10", "phone", 5, 10},
		{"spaces are trimmed", "?q=%20%20phone%20case+", "phone case", 20, 0},
		{"special characters", "?q=100%25_%5C%26", `100%_\&`, 20, 0},
		{"200 characters", "?q=" + strings.Repeat("%C3%A5", 200), strings.Repeat("å", 200), 20, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := &fakeItems{}
			rec := getItems(searchItems(items), "/search"+tt.query)

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d, body %s", rec.Code, http.StatusOK, rec.Body)
			}
			if items.text != tt.wantText {
				t.Errorf("text = %q, want %q", items.text, tt.wantText)
			}
			if items.limit != tt.wantLimit || items.offset != tt.wantOffset {
				t.Errorf("limit, offset = %d, %d, want %d, %d", items.limit, items.offset, tt.wantLimit, tt.wantOffset)
			}
		})
	}
}

func TestSearchItems_InvalidInput(t *testing.T) {
	tests := []struct{ name, query, wantError string }{
		{"missing q", "", "q is required"},
		{"empty q", "?q=", "q is required"},
		{"blank q", "?q=%20%09%0A", "q is required"},
		{"wrong case", "?Q=phone", "q is required"},
		{"two values", "?q=phone&q=lamp", "q must be given only once"},
		{"201 characters", "?q=" + strings.Repeat("%C3%A5", 201), "q must not be longer than 200 characters"},
		{"null character", "?q=a%00b", "q must be valid text"},
		{"broken UTF-8", "?q=%FF", "q must be valid text"},
		{"broken query string", "?q=%zz", "query string is not valid"},
		{"limit too large", "?q=phone&limit=101", "limit must be a whole number from 1 to 100"},
		{"negative offset", "?q=phone&offset=-1", "offset must be a whole number of 0 or more"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := &fakeItems{}
			rec := getItems(searchItems(items), "/search"+tt.query)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"`+tt.wantError+`"}`; got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
			if items.calls != 0 {
				t.Error("invalid input reached the repository")
			}
		})
	}
}

func TestSearchItems_Response(t *testing.T) {
	lamp := item.Item{
		ID: testItemID, SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "5.00",
		Status: "available", CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	tests := []struct {
		name     string
		items    *fakeItems
		wantCode int
		wantBody string
	}{
		{"match", &fakeItems{list: []item.Item{lamp}}, http.StatusOK,
			`[{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7",` +
				`"seller_id":"550e8400-e29b-41d4-a716-446655440000",` +
				`"title":"Lamp","description":"Old","price":"5.00",` +
				`"status":"available","created_at":"2026-01-02T03:04:05Z"}]`},
		{"no match", &fakeItems{list: nil}, http.StatusOK, `[]`},
		{"database failure", &fakeItems{err: errors.New("secret database detail")},
			http.StatusInternalServerError, `{"error":"internal server error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getItems(searchItems(tt.items), "/search?q=lamp")

			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
				t.Errorf("Content-Type = %q, want %q", got, want)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s\nwant   %s", got, tt.wantBody)
			}
		})
	}
}

func TestSearchItems_PassesRequestContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := &fakeItems{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/items/search?q=phone", nil).WithContext(ctx)
	searchItems(items).ServeHTTP(httptest.NewRecorder(), req)

	if items.ctx == nil || items.ctx.Err() == nil {
		t.Error("the repository did not get the request context")
	}
}

// The search path also fits /items/{id}, so this checks that each request gets
// to the right handler. Invalid input never reaches the database, so the pool
// can be nil.
func TestSearchItemsRoute(t *testing.T) {
	tests := []struct{ path, wantError string }{
		{"/search", "q is required"},
		{"/searching", "id must be a valid UUID"},
	}
	for _, tt := range tests {
		rec := getItems(NewRouter(nil), tt.path)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tt.wantError) {
			t.Errorf("%s: got %d %s, want 400 with %q", tt.path, rec.Code, rec.Body, tt.wantError)
		}
	}
}

const testBuyerID = "11111111-2222-4333-8444-555555555555"

func (f *fakeItems) Buy(ctx context.Context, id, buyerID string) (item.Item, error) {
	f.calls++
	f.ctx, f.id, f.buyer = ctx, id, buyerID
	return f.found, f.err
}

func buyItemByID(ctx context.Context, items itemBuyer, id, body string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Post("/api/v1/items/{id}/buy", buyItem(items))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/items/"+id+"/buy", strings.NewReader(body))
	r.ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func TestBuyItem_Success(t *testing.T) {
	items := &fakeItems{found: item.Item{
		ID: testItemID, SellerID: testSellerID, Title: "Lamp", Description: "Old", Price: "650.50",
		Status: "sold", CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}}
	rec := buyItemByID(context.Background(), items, testItemID, `{"buyer_id":"`+testBuyerID+`"}`)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	want := `{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7",` +
		`"seller_id":"550e8400-e29b-41d4-a716-446655440000",` +
		`"title":"Lamp","description":"Old","price":"650.50",` +
		`"status":"sold","created_at":"2026-01-02T03:04:05Z"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
	if items.id != testItemID || items.buyer != testBuyerID {
		t.Errorf("repository got item %q and buyer %q, want %q and %q", items.id, items.buyer, testItemID, testBuyerID)
	}
}

func TestBuyItem_InvalidInput(t *testing.T) {
	valid := `{"buyer_id":"` + testBuyerID + `"}`
	tests := []struct{ name, id, body, want string }{
		{"invalid item ID", "abc", valid, "id must be a valid UUID"},
		{"empty body", testItemID, ``, "request body must be a single valid JSON object"},
		{"invalid JSON", testItemID, `{`, "request body must be a single valid JSON object"},
		{"two objects", testItemID, valid + valid, "request body must be a single valid JSON object"},
		{"missing buyer", testItemID, `{}`, "buyer_id is required"},
		{"null buyer", testItemID, `{"buyer_id":null}`, "buyer_id is required"},
		{"invalid buyer", testItemID, `{"buyer_id":"abc"}`, "buyer_id must be a valid UUID"},
		{"buyer with newline", testItemID, `{"buyer_id":"` + testBuyerID + `\n"}`, "buyer_id must be a valid UUID"},
		{"buyer is a number", testItemID, `{"buyer_id":1}`, "buyer_id has the wrong JSON type"},
		{"unknown field", testItemID, `{"buyer_id":"` + testBuyerID + `","price":"1"}`, `unknown field \"price\"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := &fakeItems{}
			rec := buyItemByID(context.Background(), items, tt.id, tt.body)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"`+tt.want+`"}`; got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
			if items.calls != 0 {
				t.Error("invalid input reached the repository")
			}
		})
	}
}

func TestBuyItem_Errors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{"not found", item.ErrNotFound, http.StatusNotFound, `{"error":"item not found"}`},
		{"already sold", item.ErrAlreadySold, http.StatusConflict, `{"error":"item has already been sold"}`},
		{"own item", item.ErrOwnItem, http.StatusBadRequest, `{"error":"buyer_id must not be the seller"}`},
		{"database failure", errors.New("secret database detail"), http.StatusInternalServerError, `{"error":"internal server error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The repository adds text to its errors, so wrap them here too.
			items := &fakeItems{err: fmt.Errorf("buy item: %w", tt.err)}
			rec := buyItemByID(context.Background(), items, testItemID, `{"buyer_id":"`+testBuyerID+`"}`)

			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestBuyItem_PassesRequestContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := &fakeItems{}
	buyItemByID(ctx, items, testItemID, `{"buyer_id":"`+testBuyerID+`"}`)

	if items.ctx == nil || items.ctx.Err() == nil {
		t.Error("the repository did not get the request context")
	}
}

// An invalid ID never reaches the database, so this can use a nil pool.
func TestBuyItemRoute(t *testing.T) {
	rec := httptest.NewRecorder()
	NewRouter(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/items/abc/buy", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
