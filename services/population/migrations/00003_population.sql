-- +goose Up
-- 所有者のいる区画。人口の上限を決める。所有者がいなくなることはまだないため、IDだけを持つ
CREATE TABLE owned_parcels (
    id uuid PRIMARY KEY
);

-- ゲーム内の1日ごとの記録。最も新しい日が今の人口を表す
CREATE TABLE days (
    date         bigint      PRIMARY KEY, -- ゲーム内の起点を0とした日付
    population   bigint      NOT NULL CHECK (population >= 20),
    wanted       bigint      NOT NULL CHECK (wanted >= 0), -- 住民が欲しがった数
    bought       bigint      NOT NULL CHECK (bought BETWEEN 0 AND wanted),
    allowance_id uuid        NOT NULL UNIQUE, -- Walletへ依頼する、住民への発行のID
    issued       bigint      CHECK (issued >= 0), -- 発行された金額。結果が届くまではnull
    requested_at timestamptz NOT NULL -- 最後にWalletへ依頼した時刻
);
CREATE INDEX days_waiting ON days (requested_at) WHERE issued IS NULL;

-- +goose Down
DROP TABLE days;
DROP TABLE owned_parcels;
