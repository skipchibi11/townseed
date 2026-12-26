-- +goose Up
CREATE TABLE stocks (
    player_id text   NOT NULL,
    item_id   text   NOT NULL,
    on_hand   bigint NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    PRIMARY KEY (player_id, item_id)
);

-- 入出庫の履歴。追記だけを行い、合計は在庫数と一致する
CREATE TABLE stock_movements (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    player_id   text        NOT NULL,
    item_id     text        NOT NULL,
    quantity    bigint      NOT NULL CHECK (quantity <> 0),
    reason      text        NOT NULL,
    event_id    uuid        NOT NULL,
    occurred_at timestamptz NOT NULL,
    UNIQUE (event_id, player_id, item_id)
);

-- 種の初期付与が1人1回であることを保証する
CREATE TABLE starter_grants (
    player_id text PRIMARY KEY
);

-- +goose Down
DROP TABLE starter_grants;
DROP TABLE stock_movements;
DROP TABLE stocks;
