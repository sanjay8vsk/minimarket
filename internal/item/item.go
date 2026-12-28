// Package item stores marketplace items in PostgreSQL.
package item

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Item is an item for sale. Price is a decimal string, because floating-point
// numbers cannot hold every price exactly.
type Item struct {
	ID          string    `json:"id"`
	SellerID    string    `json:"seller_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Price       string    `json:"price"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// NewItem holds the values that a seller provides.
type NewItem struct {
	SellerID    string
	Title       string
	Description string
	Price       string
}

// ErrNotFound means that no item has the given ID.
var ErrNotFound = errors.New("item not found")

// Repository reads and writes items.
type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create saves a new item. PostgreSQL sets the ID, status and creation time.
func (r *Repository) Create(ctx context.Context, in NewItem) (Item, error) {
	const query = `
    INSERT INTO items (seller_id, title, description, price)
    VALUES ($1, $2, $3, $4)
    RETURNING id::text, seller_id::text, title, description, price::text, status, created_at`

	var it Item
	err := r.pool.QueryRow(ctx, query, in.SellerID, in.Title, in.Description, in.Price).
		Scan(&it.ID, &it.SellerID, &it.Title, &it.Description, &it.Price, &it.Status, &it.CreatedAt)
	if err != nil {
		return Item{}, fmt.Errorf("insert item: %w", err)
	}
	return it, nil
}

// List returns items that are for sale, newest first. Items with the same
// creation time are ordered by ID, so the order is always the same.
func (r *Repository) List(ctx context.Context, limit, offset int) ([]Item, error) {
	// items.id is the UUID column. A plain id would mean the text output column.
	const query = `
    SELECT id::text, seller_id::text, title, description, price::text, status, created_at
    FROM items
    WHERE status = 'available'
    ORDER BY created_at DESC, items.id DESC
    LIMIT $1 OFFSET $2`

	rows, err := r.pool.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	return items, nil
}

// Get returns the item with the given ID, whether it is for sale or sold. It
// returns ErrNotFound if there is no such item.
func (r *Repository) Get(ctx context.Context, id string) (Item, error) {
	const query = `
    SELECT id::text, seller_id::text, title, description, price::text, status, created_at
    FROM items
    WHERE id = $1`

	var it Item
	err := r.pool.QueryRow(ctx, query, id).
		Scan(&it.ID, &it.SellerID, &it.Title, &it.Description, &it.Price, &it.Status, &it.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("get item: %w", err)
	}
	return it, nil
}

// likeEscaper turns the special characters of LIKE into normal text, so that a
// search for "100%" finds exactly that.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Search returns items that are for sale and have the text anywhere in their
// title. It ignores upper and lower case. The order is the same as in List.
func (r *Repository) Search(ctx context.Context, text string, limit, offset int) ([]Item, error) {
	const query = `
    SELECT id::text, seller_id::text, title, description, price::text, status, created_at
    FROM items
    WHERE status = 'available' AND title ILIKE $1
    ORDER BY created_at DESC, items.id DESC
    LIMIT $2 OFFSET $3`

	rows, err := r.pool.Query(ctx, query, "%"+likeEscaper.Replace(text)+"%", limit, offset)
	if err != nil {
		return nil, fmt.Errorf("search items: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	if err != nil {
		return nil, fmt.Errorf("search items: %w", err)
	}
	return items, nil
}
