-- +goose Up
-- 撤去した設備。古い通知で戻らないよう、行と版を残す
ALTER TABLE fields ADD COLUMN removed boolean NOT NULL DEFAULT false;
ALTER TABLE workshops ADD COLUMN removed boolean NOT NULL DEFAULT false;
ALTER TABLE shops ADD COLUMN removed boolean NOT NULL DEFAULT false;

-- +goose Down
DELETE FROM shops WHERE removed;
DELETE FROM workshops WHERE removed;
DELETE FROM fields WHERE removed;
ALTER TABLE shops DROP COLUMN removed;
ALTER TABLE workshops DROP COLUMN removed;
ALTER TABLE fields DROP COLUMN removed;
