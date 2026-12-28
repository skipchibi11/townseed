-- +goose Up
-- 全員の地図に見せる様子を知らせるたびに増える版
ALTER TABLE workshops ADD COLUMN version bigint NOT NULL DEFAULT 0;

-- Townは過去の変更を受け取っていないため、使える設備の様子を知らせる
UPDATE workshops SET version = 1 WHERE status IN ('paying', 'ready');
INSERT INTO outbox (aggregate_id, envelope)
SELECT a.id::text, jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'production.workshop_updated.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', a.id,
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('workshopId', a.id, 'parcelId', a.parcel_id, 'version', a.version,
        'working', EXISTS (SELECT 1 FROM runs WHERE workshop_id = a.id AND status IN ('in_progress', 'storing'))))
FROM workshops a WHERE a.version = 1
ORDER BY a.id;

-- +goose Down
ALTER TABLE workshops DROP COLUMN version;
