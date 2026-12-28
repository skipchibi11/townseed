-- +goose Up
-- その日のうち、買い物を依頼した時間数。24になり、結果がそろうと次の日へ進む
ALTER TABLE days ADD COLUMN hours bigint NOT NULL DEFAULT 0 CHECK (hours BETWEEN 0 AND 24);

-- 過ぎた時間の分をまとめた、住民の買い物の依頼
CREATE TABLE purchases (
    id           uuid        PRIMARY KEY,
    date         bigint      NOT NULL REFERENCES days (date),
    from_hour    bigint      NOT NULL CHECK (from_hour >= 0),
    to_hour      bigint      NOT NULL CHECK (to_hour > from_hour AND to_hour <= 24),
    wanted       bigint      NOT NULL CHECK (wanted > 0),
    bought       bigint      CHECK (bought BETWEEN 0 AND wanted), -- 結果が届くまではnull
    requested_at timestamptz NOT NULL, -- 最後にShopへ依頼した時刻
    -- 同じ時間の分を二度買わない
    UNIQUE (date, from_hour)
);
-- 結果を待つ買い物は、街全体で1つだけ
CREATE UNIQUE INDEX purchases_waiting ON purchases ((bought IS NULL)) WHERE bought IS NULL;

-- +goose Down
DROP TABLE purchases;
ALTER TABLE days DROP COLUMN hours;
