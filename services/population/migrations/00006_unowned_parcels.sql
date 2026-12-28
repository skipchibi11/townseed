-- +goose Up
-- 運営が土地を買い取ると所有者がいなくなるため、所有者の有無と版を持つ。これまでの区画には所有者がいる
ALTER TABLE owned_parcels RENAME TO parcels;
ALTER TABLE parcels ADD COLUMN owned boolean NOT NULL DEFAULT true;
ALTER TABLE parcels ADD COLUMN version bigint NOT NULL DEFAULT 0;
ALTER TABLE parcels ALTER COLUMN owned DROP DEFAULT;
ALTER TABLE parcels ALTER COLUMN version DROP DEFAULT;

-- +goose Down
DELETE FROM parcels WHERE NOT owned;
ALTER TABLE parcels DROP COLUMN version;
ALTER TABLE parcels DROP COLUMN owned;
ALTER TABLE parcels RENAME TO owned_parcels;
