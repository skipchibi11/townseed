-- +goose Up
-- 完成した住宅のある区画。人口の上限を決める。versionより古い通知は使わない
CREATE TABLE houses (
    parcel_id uuid    PRIMARY KEY,
    completed boolean NOT NULL, -- 建築中か、撤去したならfalse
    version   bigint  NOT NULL
);

-- その日の発行の後に、Buildingへ依頼する家賃。終わった日には依頼しない
ALTER TABLE days ADD COLUMN rent_id uuid UNIQUE;
ALTER TABLE days ADD COLUMN rent_paid bigint CHECK (rent_paid >= 0); -- 払えた合計。結果が届くまではnull
ALTER TABLE days ADD COLUMN rent_requested_at timestamptz; -- 最後にBuildingへ依頼した時刻
ALTER TABLE days ADD CONSTRAINT days_rent_check CHECK ((rent_id IS NULL) = (rent_requested_at IS NULL) AND (rent_paid IS NULL OR rent_id IS NOT NULL));
CREATE INDEX days_waiting_rent ON days (rent_requested_at) WHERE rent_id IS NOT NULL AND rent_paid IS NULL;

-- +goose Down
ALTER TABLE days DROP COLUMN rent_requested_at, DROP COLUMN rent_paid, DROP COLUMN rent_id;
DROP TABLE houses;
