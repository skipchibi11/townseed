-- +goose Up
-- 所有者が付けた売り出し価格。売り出していなければnull
ALTER TABLE parcels ADD COLUMN asking_price bigint CHECK (asking_price > 0);
-- 無償で付与した初期区画と、所有者のいない区画は売り出せない
ALTER TABLE parcels ADD CONSTRAINT parcels_offered_by_owner CHECK (asking_price IS NULL OR (owner_id IS NOT NULL AND NOT starter));

-- 運営が販売する場合はseller_idが、運営が買い取る場合はbuyer_idがnullになる
ALTER TABLE parcel_purchases ALTER COLUMN buyer_id DROP NOT NULL;
ALTER TABLE parcel_purchases ADD COLUMN seller_id text;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_parties CHECK (buyer_id IS DISTINCT FROM seller_id);
-- 準備を始めたときの区画の版と、使用中でないことの答えを待っている相手
ALTER TABLE parcel_purchases ADD COLUMN transfer_version bigint NOT NULL DEFAULT 0;
ALTER TABLE parcel_purchases ADD COLUMN awaiting text[] NOT NULL DEFAULT '{}';
ALTER TABLE parcel_purchases ALTER COLUMN transfer_version DROP DEFAULT;
ALTER TABLE parcel_purchases ALTER COLUMN awaiting DROP DEFAULT;

ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_status_check;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_status_check CHECK (status IN ('preparing', 'pending', 'paying', 'completed', 'cancelled'));
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_awaiting_check CHECK ((status = 'preparing' AND awaiting <> '{}') OR status = 'cancelled' OR awaiting = '{}');

-- キーは、申し込んだプレイヤーごとに1回だけ使える
ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_buyer_id_idempotency_key_key;
CREATE UNIQUE INDEX parcel_purchases_key ON parcel_purchases (coalesce(buyer_id, seller_id), idempotency_key);

-- 区画は何度でも売買できるが、所有者を変える前の購入は、1つの区画に1つだけ
DROP INDEX parcel_purchases_single;
CREATE UNIQUE INDEX parcel_purchases_single ON parcel_purchases (parcel_id) WHERE status IN ('preparing', 'pending');
DROP INDEX parcel_purchases_unfinished;
CREATE INDEX parcel_purchases_unfinished ON parcel_purchases (requested_at) WHERE status IN ('preparing', 'pending', 'paying');

-- +goose Down
-- 売買の記録が残っていれば、下の制約に反して止まる
DROP INDEX parcel_purchases_unfinished;
CREATE INDEX parcel_purchases_unfinished ON parcel_purchases (requested_at) WHERE status IN ('pending', 'paying');
DROP INDEX parcel_purchases_single;
CREATE UNIQUE INDEX parcel_purchases_single ON parcel_purchases (parcel_id) WHERE status <> 'cancelled';
DROP INDEX parcel_purchases_key;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_buyer_id_idempotency_key_key UNIQUE (buyer_id, idempotency_key);
ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_awaiting_check;
ALTER TABLE parcel_purchases DROP CONSTRAINT parcel_purchases_status_check;
ALTER TABLE parcel_purchases ADD CONSTRAINT parcel_purchases_status_check CHECK (status IN ('pending', 'paying', 'completed', 'cancelled'));
ALTER TABLE parcel_purchases DROP COLUMN awaiting;
ALTER TABLE parcel_purchases DROP COLUMN transfer_version;
ALTER TABLE parcel_purchases DROP COLUMN seller_id;
ALTER TABLE parcel_purchases ALTER COLUMN buyer_id SET NOT NULL;
ALTER TABLE parcels DROP COLUMN asking_price;
