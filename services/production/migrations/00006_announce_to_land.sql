-- +goose Up
-- 後から設備の数を使い始めたLandは過去の通知を保存していないため、使える設備の様子をもう一度知らせる。
-- 版は変えないので、すでに受け取ったTownでは何も変わらない
INSERT INTO outbox (aggregate_id, envelope)
SELECT a.id::text, jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'production.workshop_updated.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', a.id,
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('workshopId', a.id, 'parcelId', a.parcel_id, 'version', a.version,
        'working', EXISTS (SELECT 1 FROM runs WHERE workshop_id = a.id AND status IN ('in_progress', 'storing'))))
FROM workshops a WHERE a.status IN ('paying', 'ready')
ORDER BY a.id;

-- +goose Down
-- 送った通知は取り消せない
SELECT 1;
