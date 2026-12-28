-- +goose Up
-- 区画を止めている売買のID。Landの通知は、所有者の変更と版を共有する
ALTER TABLE parcels ADD COLUMN transfer_id uuid;
-- 運営が土地を買い取り、撤去した畑。栽培の記録を残し、版を続きから数えるため、行は消さない
ALTER TABLE fields ADD COLUMN removed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fields DROP COLUMN removed;
ALTER TABLE parcels DROP COLUMN transfer_id;
