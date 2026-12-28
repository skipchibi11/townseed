-- +goose Up
-- 全員の地図に見せる様子を知らせるたびに増える版
ALTER TABLE fields ADD COLUMN version bigint NOT NULL DEFAULT 0;

-- Townは過去の変更を受け取っていないため、今ある畑の様子を知らせる
UPDATE fields SET version = 1;
INSERT INTO outbox (aggregate_id, envelope)
SELECT a.id::text, jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'farm.field_updated.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', a.id,
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('fieldId', a.id, 'parcelId', a.parcel_id, 'crop', g.crop,
        'startedAt', g.started_at, 'maturesAt', g.matures_at, 'version', a.version))
FROM fields a LEFT JOIN plantings g ON g.field_id = a.id AND g.status = 'growing'
ORDER BY a.id;

-- +goose Down
ALTER TABLE fields DROP COLUMN version;
