-- +goose Up
CREATE TABLE parcels (
    id       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    x        integer NOT NULL,
    y        integer NOT NULL,
    terrain  text    NOT NULL CHECK (terrain IN ('plain', 'water')),
    starter  boolean NOT NULL,
    owner_id text,
    version  bigint  NOT NULL DEFAULT 0,
    UNIQUE (x, y),
    CHECK (terrain = 'plain' OR (owner_id IS NULL AND NOT starter))
);

-- 初期付与が1人1回であることを保証する
CREATE TABLE starter_grants (
    player_id text PRIMARY KEY,
    parcel_id uuid NOT NULL UNIQUE REFERENCES parcels (id)
);

-- 16×16の街。x=8は川、西側の128区画は初期付与用、東側の112区画はPhase 2の販売用
INSERT INTO parcels (x, y, terrain, starter)
SELECT x, y, CASE WHEN x = 8 THEN 'water' ELSE 'plain' END, x < 8
FROM generate_series(0, 15) AS x, generate_series(0, 15) AS y;

-- +goose Down
DROP TABLE starter_grants;
DROP TABLE parcels;
