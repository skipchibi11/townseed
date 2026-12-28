-- +goose Up
-- Landのイベントから作る複製
CREATE TABLE parcels (
    id          uuid    PRIMARY KEY,
    owner_id    text    NOT NULL, -- 所有者がいなければ空
    residential boolean NOT NULL, -- 住宅地か
    transfer_id uuid,             -- 区画を止めている売買のID
    version     bigint  NOT NULL
);

-- Landから届いた参考地価の複製。人が住む家を選ぶ順を決める。dateより古い通知は使わない
CREATE TABLE reference_prices (
    parcel_id uuid   PRIMARY KEY,
    price     bigint NOT NULL CHECK (price > 0),
    date      bigint NOT NULL -- 計算した、ゲーム内の日付
);

-- idは、Walletへ依頼する建築費の確保のIDにも使う
-- started_at と completes_at はゲーム内時間（起点からの秒数）
CREATE TABLE houses (
    id              uuid        PRIMARY KEY,
    parcel_id       uuid        NOT NULL REFERENCES parcels (id),
    player_id       text        NOT NULL, -- 建てたプレイヤー。今の所有者は区画から決める
    idempotency_key uuid        NOT NULL,
    price           bigint      NOT NULL CHECK (price > 0),
    status          text        NOT NULL CHECK (status IN ('pending', 'building', 'completed', 'cancelled', 'removed')),
    cancel_reason   text        NOT NULL,
    paid            boolean     NOT NULL, -- 建築費の支払いが済んだか
    started_at      bigint      NOT NULL, -- 建築が始まるまでは0
    completes_at    bigint      NOT NULL,
    version         bigint      NOT NULL, -- 様子を知らせるたびに、区画ごとに増える版
    requested_at    timestamptz NOT NULL, -- 最後にWalletへ依頼した時刻
    UNIQUE (player_id, idempotency_key),
    CHECK ((status = 'cancelled') = (cancel_reason <> '')),
    CHECK (status IN ('pending', 'cancelled') OR started_at < completes_at),
    CHECK (NOT paid OR status NOT IN ('pending', 'cancelled'))
);
-- 1つの区画に住宅は1軒だけ。撤去した住宅は、家賃の記録のために残す
CREATE UNIQUE INDEX houses_single ON houses (parcel_id) WHERE status NOT IN ('cancelled', 'removed');
CREATE INDEX houses_due ON houses (completes_at) WHERE status = 'building';
CREATE INDEX houses_waiting ON houses (requested_at) WHERE NOT paid AND status <> 'cancelled';

-- 街全体の1日分の家賃。idはPopulationが決める
CREATE TABLE rents (
    id         uuid   PRIMARY KEY,
    date       bigint NOT NULL UNIQUE CHECK (date >= 0),
    population bigint NOT NULL CHECK (population >= 0),
    paid       bigint CHECK (paid >= 0) -- 払えた合計。すべての家で決まるまではnull
);

-- 人が住む家ごとの、1日分の家賃。idは、Walletへ依頼する確保のIDにも使う
CREATE TABLE rent_payments (
    id           uuid        PRIMARY KEY,
    rent_id      uuid        NOT NULL REFERENCES rents (id),
    house_id     uuid        NOT NULL REFERENCES houses (id),
    date         bigint      NOT NULL,
    payee_id     text        NOT NULL CHECK (payee_id <> ''),
    amount       bigint      NOT NULL CHECK (amount > 0),
    status       text        NOT NULL CHECK (status IN ('pending', 'paying', 'paid', 'rejected')),
    requested_at timestamptz NOT NULL, -- 最後にWalletへ依頼した時刻
    -- 1軒につき、1日に1回だけ払う
    UNIQUE (house_id, date)
);
CREATE INDEX rent_payments_rent ON rent_payments (rent_id);
CREATE INDEX rent_payments_waiting ON rent_payments (requested_at) WHERE status IN ('pending', 'paying');

-- +goose Down
DROP TABLE rent_payments;
DROP TABLE rents;
DROP TABLE houses;
DROP TABLE reference_prices;
DROP TABLE parcels;
