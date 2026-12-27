-- +goose Up
-- 区画の購入。idはWalletへ依頼する代金の確保のIDにも使う
CREATE TABLE parcel_purchases (
    id              uuid        PRIMARY KEY,
    parcel_id       uuid        NOT NULL REFERENCES parcels (id),
    buyer_id        text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    price           bigint      NOT NULL CHECK (price > 0),
    status          text        NOT NULL CHECK (status IN ('pending', 'paying', 'completed', 'cancelled')),
    cancel_reason   text        NOT NULL,
    requested_at    timestamptz NOT NULL, -- 最後にWalletへ依頼した時刻
    UNIQUE (buyer_id, idempotency_key),
    CHECK ((status = 'cancelled') = (cancel_reason <> ''))
);

-- 1つの区画で同時に進む購入は1つだけで、売れるのは1回だけ
CREATE UNIQUE INDEX parcel_purchases_single ON parcel_purchases (parcel_id) WHERE status <> 'cancelled';
CREATE INDEX parcel_purchases_unfinished ON parcel_purchases (requested_at) WHERE status IN ('pending', 'paying');

-- +goose Down
DROP TABLE parcel_purchases;
