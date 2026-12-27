-- +goose Up
-- Landのイベントから作る複製
CREATE TABLE parcels (
    id       uuid    PRIMARY KEY,
    owner_id text    NOT NULL,
    business boolean NOT NULL, -- 商工業地か
    version  bigint  NOT NULL
);

-- idは、Walletへ依頼する代金の確保のIDにも使う
CREATE TABLE shops (
    id              uuid        PRIMARY KEY,
    parcel_id       uuid        NOT NULL REFERENCES parcels (id),
    player_id       text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    price           bigint      NOT NULL CHECK (price > 0),
    status          text        NOT NULL CHECK (status IN ('pending', 'paying', 'ready', 'cancelled')),
    cancel_reason   text        NOT NULL,
    requested_at    timestamptz NOT NULL, -- 最後にWalletへ依頼した時刻
    UNIQUE (player_id, idempotency_key),
    CHECK ((status = 'cancelled') = (cancel_reason <> ''))
);
-- 1つの区画に店舗は1つだけ
CREATE UNIQUE INDEX shops_single ON shops (parcel_id) WHERE status <> 'cancelled';
CREATE INDEX shops_unfinished ON shops (requested_at) WHERE status IN ('pending', 'paying');

-- idは、Inventoryへ依頼する引当のIDにも使う
CREATE TABLE displays (
    id              uuid        PRIMARY KEY,
    shop_id         uuid        NOT NULL REFERENCES shops (id),
    player_id       text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    shelf           bigint      NOT NULL CHECK (shelf BETWEEN 1 AND 3),
    item_id         text        NOT NULL,
    unit_price      bigint      NOT NULL CHECK (unit_price > 0),
    quantity        bigint      NOT NULL CHECK (quantity > 0),
    remaining       bigint      NOT NULL CHECK (remaining BETWEEN 0 AND quantity),
    status          text        NOT NULL CHECK (status IN ('reserving', 'open', 'withdrawing', 'withdrawn', 'sold_out', 'rejected')),
    reject_reason   text        NOT NULL,
    visited_date    bigint      NOT NULL, -- 街の客が最後に来た、ゲーム内の日付
    requested_at    timestamptz NOT NULL, -- 最後にInventoryへ依頼した時刻
    UNIQUE (player_id, idempotency_key),
    CHECK ((status = 'rejected') = (reject_reason <> ''))
);
-- 1つの棚に並べられる商品は1つだけ
CREATE UNIQUE INDEX displays_single ON displays (shop_id, shelf) WHERE status IN ('reserving', 'open', 'withdrawing');
CREATE INDEX displays_visitable ON displays (visited_date) WHERE status = 'open' AND remaining > 0;
CREATE INDEX displays_waiting ON displays (requested_at) WHERE status IN ('reserving', 'withdrawing');

-- idは、Inventoryへ依頼する出庫と、Walletへ依頼する支払いのIDにも使う
CREATE TABLE sales (
    id           uuid        PRIMARY KEY,
    display_id   uuid        NOT NULL REFERENCES displays (id),
    player_id    text        NOT NULL,
    quantity     bigint      NOT NULL CHECK (quantity > 0),
    total        bigint      NOT NULL CHECK (total > 0),
    date         bigint      NOT NULL, -- ゲーム内の日付
    status       text        NOT NULL CHECK (status IN ('issuing', 'paying', 'completed')),
    requested_at timestamptz NOT NULL, -- 最後に依頼した時刻
    -- 同じ棚の商品が、同じ日に二度売れないことを保証する
    UNIQUE (display_id, date)
);
CREATE INDEX sales_unfinished ON sales (requested_at) WHERE status IN ('issuing', 'paying');

-- +goose Down
DROP TABLE sales;
DROP TABLE displays;
DROP TABLE shops;
DROP TABLE parcels;
