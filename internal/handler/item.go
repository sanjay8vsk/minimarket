package handler

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/sanjay8vsk/minimarket/internal/item"
)

const (
	maxTitleLength       = 200
	maxDescriptionLength = 5000

	defaultLimit = 20
	maxLimit     = 100
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	// The price column is NUMERIC(12, 2): 10 digits before the point, 2 after.
	pricePattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,9})(\.[0-9]{1,2})?$`)
)

// itemCreator is the part of item.Repository that createItem needs. It lets
// the tests run without a real database.
type itemCreator interface {
	Create(ctx context.Context, in item.NewItem) (item.Item, error)
}

type createItemRequest struct {
	SellerID    string `json:"seller_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       string `json:"price"`
}

func createItem(items itemCreator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req createItemRequest
		if err := readJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		in, err := req.validate()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		created, err := items.Create(r.Context(), in)
		if err != nil {
			log.Printf("[%s] create item: %v", middleware.GetReqID(r.Context()), err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeJSON(w, http.StatusCreated, created)
	}
}

// validate checks the request and returns the trimmed values.
func (req createItemRequest) validate() (item.NewItem, error) {
	in := item.NewItem{
		SellerID:    req.SellerID,
		Title:       strings.TrimSpace(req.Title),
		Description: strings.TrimSpace(req.Description),
		Price:       req.Price,
	}

	switch {
	case in.SellerID == "":
		return in, errors.New("seller_id is required")
	case !uuidPattern.MatchString(in.SellerID):
		return in, errors.New("seller_id must be a valid UUID")
	case in.Title == "":
		return in, errors.New("title is required")
	case utf8.RuneCountInString(in.Title) > maxTitleLength:
		return in, errors.New("title must not be longer than 200 characters")
	case in.Description == "":
		return in, errors.New("description is required")
	case utf8.RuneCountInString(in.Description) > maxDescriptionLength:
		return in, errors.New("description must not be longer than 5000 characters")
	case strings.ContainsRune(in.Title+in.Description, 0):
		// PostgreSQL text cannot store this character.
		return in, errors.New("title and description must not contain a null character")
	case in.Price == "":
		return in, errors.New("price is required")
	case !pricePattern.MatchString(in.Price) || strings.Trim(in.Price, "0.") == "":
		return in, errors.New("price must be a positive number with at most 10 digits before the decimal point and 2 after")
	}
	return in, nil
}

// itemLister is the part of item.Repository that listItems needs.
type itemLister interface {
	List(ctx context.Context, limit, offset int) ([]item.Item, error)
}

func listItems(items itemLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit, offset, err := parsePage(r.URL.RawQuery)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		found, err := items.List(r.Context(), limit, offset)
		if err != nil {
			log.Printf("[%s] list items: %v", middleware.GetReqID(r.Context()), err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if found == nil {
			found = []item.Item{} // a nil slice would become null in JSON
		}
		writeJSON(w, http.StatusOK, found)
	}
}

// parsePage reads limit and offset from the query string.
func parsePage(rawQuery string) (limit, offset int, err error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return 0, 0, errors.New("query string is not valid")
	}
	limit, err = pageParam(query, "limit", defaultLimit)
	if err != nil || limit < 1 || limit > maxLimit {
		return 0, 0, errors.New("limit must be a whole number from 1 to 100")
	}
	offset, err = pageParam(query, "offset", 0)
	if err != nil {
		return 0, 0, errors.New("offset must be a whole number of 0 or more")
	}
	return limit, offset, nil
}

// pageParam returns the fallback if the parameter is missing. An empty,
// repeated or signed value is an error.
func pageParam(query url.Values, name string, fallback int) (int, error) {
	values, ok := query[name]
	if !ok {
		return fallback, nil
	}
	if len(values) != 1 {
		return 0, errors.New("parameter is repeated")
	}
	n, err := strconv.ParseUint(values[0], 10, 63) // 63 bits always fit in an int64
	return int(n), err
}

// itemGetter is the part of item.Repository that getItem needs.
type itemGetter interface {
	Get(ctx context.Context, id string) (item.Item, error)
}

func getItem(items itemGetter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !uuidPattern.MatchString(id) {
			writeError(w, http.StatusBadRequest, "id must be a valid UUID")
			return
		}

		found, err := items.Get(r.Context(), id)
		if errors.Is(err, item.ErrNotFound) {
			writeError(w, http.StatusNotFound, "item not found")
			return
		}
		if err != nil {
			log.Printf("[%s] get item: %v", middleware.GetReqID(r.Context()), err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeJSON(w, http.StatusOK, found)
	}
}

// itemSearcher is the part of item.Repository that searchItems needs.
type itemSearcher interface {
	Search(ctx context.Context, text string, limit, offset int) ([]item.Item, error)
}

func searchItems(items itemSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit, offset, err := parsePage(r.URL.RawQuery)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		text, err := parseSearchText(r.URL.Query())
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		found, err := items.Search(r.Context(), text, limit, offset)
		if err != nil {
			log.Printf("[%s] search items: %v", middleware.GetReqID(r.Context()), err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if found == nil {
			found = []item.Item{} // a nil slice would become null in JSON
		}
		writeJSON(w, http.StatusOK, found)
	}
}

// parseSearchText reads q from the query string and trims it.
func parseSearchText(query url.Values) (string, error) {
	if len(query["q"]) > 1 {
		return "", errors.New("q must be given only once")
	}
	text := strings.TrimSpace(query.Get("q"))

	switch {
	case text == "":
		return "", errors.New("q is required")
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		// PostgreSQL would refuse this text with an error.
		return "", errors.New("q must be valid text")
	case utf8.RuneCountInString(text) > maxTitleLength:
		return "", errors.New("q must not be longer than 200 characters")
	}
	return text, nil
}

// itemBuyer is the part of item.Repository that buyItem needs.
type itemBuyer interface {
	Buy(ctx context.Context, id, buyerID string) (item.Item, error)
}

type buyItemRequest struct {
	BuyerID string `json:"buyer_id"`
}

func buyItem(items itemBuyer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !uuidPattern.MatchString(id) {
			writeError(w, http.StatusBadRequest, "id must be a valid UUID")
			return
		}
		var req buyItemRequest
		if err := readJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.BuyerID == "" {
			writeError(w, http.StatusBadRequest, "buyer_id is required")
			return
		}
		if !uuidPattern.MatchString(req.BuyerID) {
			writeError(w, http.StatusBadRequest, "buyer_id must be a valid UUID")
			return
		}

		sold, err := items.Buy(r.Context(), id, req.BuyerID)
		switch {
		case errors.Is(err, item.ErrNotFound):
			writeError(w, http.StatusNotFound, "item not found")
		case errors.Is(err, item.ErrAlreadySold):
			writeError(w, http.StatusConflict, "item has already been sold")
		case errors.Is(err, item.ErrOwnItem):
			writeError(w, http.StatusBadRequest, "buyer_id must not be the seller")
		case err != nil:
			log.Printf("[%s] %v", middleware.GetReqID(r.Context()), err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		default:
			writeJSON(w, http.StatusOK, sold)
		}
	}
}
