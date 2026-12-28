-- +goose Up
-- 担当サービスから届いた、全員に見せる様子の複製。versionより古い通知は使わない
CREATE TABLE fields (
    parcel_id  uuid PRIMARY KEY,
    crop       text,
    started_at bigint,
    matures_at bigint,
    version    bigint NOT NULL,
    CHECK (num_nulls(crop, started_at, matures_at) IN (0, 3))
);

CREATE TABLE workshops (
    parcel_id uuid PRIMARY KEY,
    working   boolean NOT NULL,
    version   bigint  NOT NULL
);

CREATE TABLE shops (
    parcel_id uuid PRIMARY KEY,
    stocked   boolean NOT NULL,
    visits    bigint  NOT NULL CHECK (visits >= 0),
    version   bigint  NOT NULL
);

-- +goose Down
DROP TABLE shops, workshops, fields;
