-- +goose Up
ALTER TABLE stocks ADD COLUMN reserved bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT stocks_reserved_check CHECK (reserved >= 0 AND reserved <= on_hand);

-- 断った依頼も残し、再送に同じ結果を返す
CREATE TABLE reservations (
    id            uuid   PRIMARY KEY,
    player_id     text   NOT NULL,
    item_id       text   NOT NULL,
    quantity      bigint NOT NULL CHECK (quantity > 0),
    remaining     bigint NOT NULL CHECK (remaining >= 0 AND remaining <= quantity),
    status        text   NOT NULL CHECK (status IN ('placed', 'rejected', 'released')),
    reject_reason text   NOT NULL,
    CHECK (status = 'placed' OR remaining = 0),
    CHECK ((status = 'rejected') = (reject_reason <> ''))
);

CREATE TABLE transfers (
    id             uuid    PRIMARY KEY,
    reservation_id uuid    NOT NULL REFERENCES reservations (id),
    recipient_id   text    NOT NULL,
    quantity       bigint  NOT NULL CHECK (quantity > 0),
    completed      boolean NOT NULL
);

-- +goose Down
DROP TABLE transfers;
DROP TABLE reservations;
ALTER TABLE stocks DROP COLUMN reserved;
