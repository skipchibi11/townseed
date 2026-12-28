-- +goose Up
-- Buildingから届いた住宅の様子。撤去した後も、古い通知で戻らないよう行と版を残す
CREATE TABLE houses (
    parcel_id uuid    PRIMARY KEY,
    completed boolean NOT NULL,
    removed   boolean NOT NULL,
    version   bigint  NOT NULL
);

-- +goose Down
DROP TABLE houses;
