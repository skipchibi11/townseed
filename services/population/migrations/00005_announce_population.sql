-- +goose Up
-- 後から通知を受け取り始めたTownのために、今の人口を知らせる。次の日からは、日が始まるたびに知らせる
INSERT INTO outbox (aggregate_id, envelope)
SELECT 'population', jsonb_build_object(
    'eventId', gen_random_uuid(),
    'eventType', 'population.population_updated.v1',
    'occurredAt', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'aggregateId', 'population',
    'correlationId', gen_random_uuid(),
    'data', jsonb_build_object('population', population, 'version', date + 1))
FROM days ORDER BY date DESC LIMIT 1;

-- +goose Down
-- 送った通知は取り消せない
SELECT 1;
