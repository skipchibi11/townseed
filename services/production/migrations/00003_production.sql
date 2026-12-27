-- +goose Up
-- Landのイベントから作る複製
CREATE TABLE parcels (
    id       uuid    PRIMARY KEY,
    owner_id text    NOT NULL,
    business boolean NOT NULL, -- 商工業地か
    version  bigint  NOT NULL
);

-- idは、Walletへ依頼する代金の確保のIDにも使う
CREATE TABLE workshops (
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
-- 1つの区画に加工場は1つだけ
CREATE UNIQUE INDEX workshops_single ON workshops (parcel_id) WHERE status <> 'cancelled';
CREATE INDEX workshops_unfinished ON workshops (requested_at) WHERE status IN ('pending', 'paying');

-- idは、Inventoryへ依頼する出庫と入庫のIDにも使う
-- started_at と completes_at はゲーム内時間（起点からの秒数）
CREATE TABLE runs (
    id              uuid        PRIMARY KEY,
    workshop_id     uuid        NOT NULL REFERENCES workshops (id),
    player_id       text        NOT NULL,
    idempotency_key uuid        NOT NULL,
    recipe          text        NOT NULL,
    batches         bigint      NOT NULL CHECK (batches BETWEEN 1 AND 10),
    output          bigint      NOT NULL CHECK (output > 0),
    status          text        NOT NULL CHECK (status IN ('awaiting_materials', 'in_progress', 'storing', 'completed', 'rejected')),
    reject_reason   text        NOT NULL,
    started_at      bigint      NOT NULL, -- 始まるまでは0
    completes_at    bigint      NOT NULL,
    requested_at    timestamptz NOT NULL, -- 最後にInventoryへ依頼した時刻
    UNIQUE (player_id, idempotency_key),
    CHECK ((status = 'rejected') = (reject_reason <> '')),
    CHECK (status IN ('awaiting_materials', 'rejected') OR started_at < completes_at)
);
-- 1つの加工場で同時に進む製造は1つだけ
CREATE UNIQUE INDEX runs_active ON runs (workshop_id) WHERE status IN ('awaiting_materials', 'in_progress', 'storing');
CREATE INDEX runs_due ON runs (completes_at) WHERE status = 'in_progress';
CREATE INDEX runs_waiting ON runs (requested_at) WHERE status IN ('awaiting_materials', 'storing');

-- +goose Down
DROP TABLE runs;
DROP TABLE workshops;
DROP TABLE parcels;
