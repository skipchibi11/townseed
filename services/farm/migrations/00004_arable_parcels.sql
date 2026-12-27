-- +goose Up
-- 畑を作れる区画か。これまでの区画はすべて農地
ALTER TABLE parcels ADD COLUMN arable boolean NOT NULL DEFAULT true;
ALTER TABLE parcels ALTER COLUMN arable DROP DEFAULT;

-- +goose Down
ALTER TABLE parcels DROP COLUMN arable;
