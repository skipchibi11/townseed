-- +goose Up
-- 参考地価。docs/adr/0020-reference-price.md を参照。区画の売買を待たせないよう、区画とは別の表に置く
CREATE TABLE reference_prices (
    parcel_id uuid   PRIMARY KEY REFERENCES parcels (id),
    price     bigint NOT NULL CHECK (price > 0)
);
-- 参考地価を計算した、最後のゲーム内の日付
ALTER TABLE town ADD COLUMN priced_date bigint NOT NULL DEFAULT -1;

-- 地価の計算に使う、設備と景観の複製。versionより古い通知は使わない
CREATE TABLE facilities (
    parcel_id uuid    NOT NULL,
    kind      text    NOT NULL CHECK (kind IN ('workshop', 'shop')),
    removed   boolean NOT NULL,
    version   bigint  NOT NULL,
    PRIMARY KEY (parcel_id, kind)
);
CREATE TABLE landscape (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    stage    bigint  NOT NULL CHECK (stage >= 1),
    version  bigint  NOT NULL
);
INSERT INTO landscape (stage, version) VALUES (1, 0);

-- 直近の売買価格を探す。購入のIDは、受け付けた順に大きくなる
CREATE INDEX parcel_purchases_sold ON parcel_purchases (parcel_id, id DESC) WHERE status IN ('paying', 'completed');

-- +goose Down
DROP INDEX parcel_purchases_sold;
DROP TABLE landscape;
DROP TABLE facilities;
ALTER TABLE town DROP COLUMN priced_date;
DROP TABLE reference_prices;
