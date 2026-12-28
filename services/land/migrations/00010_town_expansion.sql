-- +goose Up
-- 街を広げた回数。広げる処理はこの行をロックし、同時に2回広がらないようにする
CREATE TABLE town (
    only_row   boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    expansions integer NOT NULL CHECK (expansions BETWEEN 0 AND 4)
);
INSERT INTO town (expansions) SELECT (max(y) - 15) / 8 FROM parcels;

-- +goose Down
-- 増えた区画には所有者がいる可能性があるため、残す
DROP TABLE town;
