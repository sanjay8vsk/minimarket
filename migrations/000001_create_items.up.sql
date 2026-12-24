CREATE TABLE items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    seller_id UUID NOT NULL,
    buyer_id UUID,
    title VARCHAR(200) NOT NULL,
    description TEXT NOT NULL,
    price NUMERIC(12, 2) NOT NULL CHECK (price > 0),
    status VARCHAR(20) NOT NULL DEFAULT 'available'
        CHECK (status IN ('available', 'sold')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT items_status_buyer_check CHECK (
        (status = 'available' AND buyer_id IS NULL)
        OR
        (status = 'sold' AND buyer_id IS NOT NULL)
    )
);

CREATE INDEX idx_items_status_created_at
    ON items (status, created_at DESC);

CREATE INDEX idx_items_seller_id
    ON items (seller_id);