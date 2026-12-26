package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sanjay8vsk/minimarket/internal/item"
)

const testSellerID = "550e8400-e29b-41d4-a716-446655440000"

// fakeItems stands in for item.Repository and records what it was given.
type fakeItems struct {
	err   error
	calls int
	got   item.NewItem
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
