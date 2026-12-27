-- +goose Up
-- 断った依頼も残し、再送に同じ結果を返す
CREATE TABLE issues (
    id            uuid     PRIMARY KEY,
    player_id     text     NOT NULL,
    item_ids      text[]   NOT NULL,
    quantities    bigint[] NOT NULL CHECK (0 < ALL (quantities)),
    reject_reason text     NOT NULL, -- 出庫したものは空
    CHECK (cardinality(item_ids) > 0 AND cardinality(item_ids) = cardinality(quantities))
);

CREATE TABLE receipts (
    id        uuid   PRIMARY KEY,
    player_id text   NOT NULL,
    item_id   text   NOT NULL,
    quantity  bigint NOT NULL CHECK (quantity > 0)
);

-- +goose Down
DROP TABLE receipts;
DROP TABLE issues;
