-- +goose Up
-- 用途は所有者が決まるときに付く。これまでの区画はすべて農地
ALTER TABLE parcels ADD COLUMN land_use text CHECK (land_use IN ('farmland', 'business'));
UPDATE parcels SET land_use = 'farmland' WHERE owner_id IS NOT NULL;
ALTER TABLE parcels ADD CONSTRAINT parcels_use_with_owner CHECK ((owner_id IS NULL) = (land_use IS NULL));

ALTER TABLE parcel_purchases ADD COLUMN land_use text NOT NULL DEFAULT 'farmland' CHECK (land_use IN ('farmland', 'business'));
ALTER TABLE parcel_purchases ALTER COLUMN land_use DROP DEFAULT;

-- +goose Down
ALTER TABLE parcel_purchases DROP COLUMN land_use;
ALTER TABLE parcels DROP COLUMN land_use;
