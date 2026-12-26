-- +goose Up
-- 状態の変更と同じトランザクションで書き、送信後に削除する
CREATE TABLE outbox (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    aggregate_id text  NOT NULL,
    envelope     jsonb NOT NULL
);

-- +goose Down
DROP TABLE outbox;
