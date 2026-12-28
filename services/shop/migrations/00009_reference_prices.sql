-- +goose Up
-- Landから届いた参考地価の複製。同じ価格の棚から売る順を決める。dateより古い通知は使わない
CREATE TABLE reference_prices (
    parcel_id uuid   PRIMARY KEY,
    price     bigint NOT NULL CHECK (price > 0),
    date      bigint NOT NULL -- 計算した、ゲーム内の日付
);

-- +goose Down
DROP TABLE reference_prices;
