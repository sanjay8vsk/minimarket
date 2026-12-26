package handler

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/sanjay8vsk/minimarket/internal/item"
)

const maxTitleLength = 200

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
