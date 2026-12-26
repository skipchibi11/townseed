-- +goose Up
CREATE TABLE players (
    id           text PRIMARY KEY,
    display_name text NOT NULL,
    created_at   timestamptz NOT NULL
);

CREATE TABLE town_capacity (
    only_row    boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    max_players integer NOT NULL CHECK (max_players >= 0),
    registered  integer NOT NULL DEFAULT 0 CHECK (registered BETWEEN 0 AND max_players)
);
-- Landサービスの初期付与用の区画数（128）と一致させる
INSERT INTO town_capacity (max_players) VALUES (128);

-- +goose Down
DROP TABLE town_capacity;
DROP TABLE players;
