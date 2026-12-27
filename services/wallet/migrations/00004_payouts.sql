-- +goose Up
-- 運営が通貨を発行してプレイヤーへ支払った記録。再送に同じ結果を返す
CREATE TABLE payouts (
    id        uuid   PRIMARY KEY,
    player_id text   NOT NULL,
    amount    bigint NOT NULL CHECK (amount > 0),
    purpose   text   NOT NULL
);
ALTER TABLE ledger_entries ADD COLUMN payout_id uuid UNIQUE REFERENCES payouts (id),
    ADD CONSTRAINT ledger_entries_single_source CHECK (hold_id IS NULL OR payout_id IS NULL);

-- +goose Down
ALTER TABLE ledger_entries DROP COLUMN payout_id;
DROP TABLE payouts;
