// Package item stores marketplace items in PostgreSQL.
package item

import (
	"context"
	"fmt"
	"time"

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
