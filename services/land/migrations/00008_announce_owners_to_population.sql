-- +goose Up
-- 後から加わったPopulationは過去の通知を受け取っていないため、今の所有者と用途をもう一度知らせる。
-- 版は変えないので、すでに受け取ったサービスでは何も変わらない
INSERT INTO outbox (aggregate_id, envelope)
SELECT id::text, jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'land.parcel_owner_changed.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', id,
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('parcelId', id, 'ownerId', owner_id, 'use', land_use, 'version', version))
FROM parcels WHERE owner_id IS NOT NULL
ORDER BY y, x;

-- +goose Down
-- 送った通知は取り消せない
SELECT 1;
