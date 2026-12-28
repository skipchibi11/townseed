-- +goose Up
-- 区画を止めている売買のID。Landの通知は、所有者の変更と版を共有する
ALTER TABLE parcels ADD COLUMN transfer_id uuid;
-- 運営が土地を買い取り、撤去した加工場。製造の記録のため、行は消さない
ALTER TABLE workshops DROP CONSTRAINT workshops_status_check;
ALTER TABLE workshops ADD CONSTRAINT workshops_status_check CHECK (status IN ('pending', 'paying', 'ready', 'cancelled', 'removed'));
DROP INDEX workshops_single;
CREATE UNIQUE INDEX workshops_single ON workshops (parcel_id) WHERE status NOT IN ('cancelled', 'removed');

-- +goose Down
-- 撤去した加工場が残っていれば、下の制約に反して止まる
DROP INDEX workshops_single;
CREATE UNIQUE INDEX workshops_single ON workshops (parcel_id) WHERE status <> 'cancelled';
ALTER TABLE workshops DROP CONSTRAINT workshops_status_check;
ALTER TABLE workshops ADD CONSTRAINT workshops_status_check CHECK (status IN ('pending', 'paying', 'ready', 'cancelled'));
ALTER TABLE parcels DROP COLUMN transfer_id;
