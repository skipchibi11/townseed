-- +goose Up
-- 全員の地図に見せる様子を知らせるたびに増える版
ALTER TABLE shops ADD COLUMN version bigint NOT NULL DEFAULT 0;
-- 街の客が買い物に来た回数の合計
ALTER TABLE shops ADD COLUMN visits bigint NOT NULL DEFAULT 0 CHECK (visits >= 0);

-- Townは過去の変更を受け取っていないため、使える設備の様子を知らせる
UPDATE shops SET version = 1 WHERE status IN ('paying', 'ready');
INSERT INTO outbox (aggregate_id, envelope)
SELECT a.id::text, jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'shop.shop_updated.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', a.id,
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('shopId', a.id, 'parcelId', a.parcel_id, 'visits', a.visits, 'version', a.version,
        'stocked', EXISTS (SELECT 1 FROM displays WHERE shop_id = a.id AND status IN ('open', 'withdrawing'))))
FROM shops a WHERE a.version = 1
ORDER BY a.id;

-- +goose Down
ALTER TABLE shops DROP COLUMN visits;
ALTER TABLE shops DROP COLUMN version;
