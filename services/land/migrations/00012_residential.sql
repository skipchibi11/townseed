-- +goose Up
-- 用途に住宅地を加え、参考地価の計算のために、完成した住宅も複製に持つ。docs/adr/0021-housing.md を参照
ALTER TABLE parcels DROP CONSTRAINT parcels_land_use_check;
ALTER TABLE parcels ADD CONSTRAINT parcels_land_use_check CHECK (land_use IN ('farmland', 'business', 'residential'));
ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_land_use_check;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_land_use_check CHECK (land_use IN ('farmland', 'business', 'residential'));
ALTER TABLE facilities DROP CONSTRAINT facilities_kind_check;
ALTER TABLE facilities ADD CONSTRAINT facilities_kind_check CHECK (kind IN ('workshop', 'shop', 'house'));

-- +goose Down
-- 住宅地が残っていれば、下の制約に反して止まる
ALTER TABLE facilities DROP CONSTRAINT facilities_kind_check;
DELETE FROM facilities WHERE kind = 'house';
ALTER TABLE facilities ADD CONSTRAINT facilities_kind_check CHECK (kind IN ('workshop', 'shop'));
ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_land_use_check;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_land_use_check CHECK (land_use IN ('farmland', 'business'));
ALTER TABLE parcels DROP CONSTRAINT parcels_land_use_check;
ALTER TABLE parcels ADD CONSTRAINT parcels_land_use_check CHECK (land_use IN ('farmland', 'business'));
