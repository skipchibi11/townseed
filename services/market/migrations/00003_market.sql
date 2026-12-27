-- +goose Up
-- idは、Inventoryへ依頼する引当のIDにも使う
CREATE TABLE listings (
    id              uuid        PRIMARY KEY,
    seller_id       text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    item_id         text        NOT NULL,
    unit_price      bigint      NOT NULL CHECK (unit_price > 0),
    quantity        bigint      NOT NULL CHECK (quantity > 0),
    remaining       bigint      NOT NULL CHECK (remaining >= 0 AND remaining <= quantity),
    status          text        NOT NULL CHECK (status IN ('reserving', 'open', 'withdrawing', 'withdrawn', 'sold_out', 'rejected')),
    reject_reason   text        NOT NULL,
    requested_at    timestamptz NOT NULL, -- 最後にInventoryへ依頼した時刻
    UNIQUE (seller_id, idempotency_key),
    CHECK ((status = 'rejected') = (reject_reason <> ''))
);
CREATE INDEX listings_open ON listings (unit_price, id) WHERE status = 'open';

-- idは、Walletへ依頼する代金の確保と、Inventoryへ依頼する移転のIDにも使う
CREATE TABLE orders (
    id              uuid        PRIMARY KEY,
    listing_id      uuid        NOT NULL REFERENCES listings (id),
    buyer_id        text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    quantity        bigint      NOT NULL CHECK (quantity > 0),
    total           bigint      NOT NULL CHECK (total > 0),
    status          text        NOT NULL CHECK (status IN ('pending', 'funds_held', 'goods_transferred', 'compensating', 'completed', 'cancelled')),
    cancel_reason   text        NOT NULL,
    requested_at    timestamptz NOT NULL, -- 最後にWalletかInventoryへ依頼した時刻
    completed_at    timestamptz,
    UNIQUE (buyer_id, idempotency_key),
    CHECK ((status = 'cancelled') = (cancel_reason <> '')),
    CHECK ((status = 'completed') = (completed_at IS NOT NULL))
);
CREATE INDEX orders_active ON orders (listing_id) WHERE status NOT IN ('completed', 'cancelled');
CREATE INDEX orders_unfinished ON orders (requested_at) WHERE status NOT IN ('completed', 'cancelled');

-- +goose Down
DROP TABLE orders;
DROP TABLE listings;
