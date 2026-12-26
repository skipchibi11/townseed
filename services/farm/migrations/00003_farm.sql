-- +goose Up
-- Landのイベントから作る複製。区画を耕作できるプレイヤーを表す
CREATE TABLE parcels (
    id            uuid   PRIMARY KEY,
    cultivator_id text   NOT NULL,
    version       bigint NOT NULL
);

CREATE TABLE fields (
    id        uuid PRIMARY KEY,
    parcel_id uuid NOT NULL UNIQUE REFERENCES parcels (id)
);

-- started_at と matures_at はゲーム内時間（起点からの秒数）
CREATE TABLE plantings (
    id              uuid PRIMARY KEY,
    field_id        uuid NOT NULL REFERENCES fields (id),
    player_id       text NOT NULL,
    idempotency_key text NOT NULL,
    crop            text NOT NULL,
    status          text NOT NULL CHECK (status IN ('awaiting_seed', 'growing', 'harvested', 'rejected')),
    started_at      bigint,
    matures_at      bigint,
    UNIQUE (player_id, idempotency_key),
    CHECK (status IN ('awaiting_seed', 'rejected') OR started_at < matures_at)
);

-- 1つの畑で同時に進む栽培は1つだけ
CREATE UNIQUE INDEX plantings_active ON plantings (field_id) WHERE status IN ('awaiting_seed', 'growing');

-- +goose Down
DROP TABLE plantings;
DROP TABLE fields;
DROP TABLE parcels;
