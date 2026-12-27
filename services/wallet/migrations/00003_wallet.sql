-- +goose Up
-- 通貨の設計は docs/adr/0006-currency-and-ledger.md を参照。全口座の残高の合計は常に0になる
CREATE TABLE accounts (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind      text   NOT NULL CHECK (kind IN ('operator', 'player')),
    player_id text   UNIQUE,
    balance   bigint NOT NULL DEFAULT 0,
    held      bigint NOT NULL DEFAULT 0 CHECK (held >= 0),
    CHECK ((kind = 'player') = (player_id IS NOT NULL)),
    -- 運営の口座だけは負の残高を認める
    CHECK (held <= balance OR (kind = 'operator' AND held = 0))
);
CREATE UNIQUE INDEX accounts_single_operator ON accounts (kind) WHERE kind = 'operator';
INSERT INTO accounts (kind) VALUES ('operator');

-- 支払先は確保の時点で決め、後から変えない。口座がなく断った依頼も残すため、外部キーにしない
CREATE TABLE holds (
    id              uuid   PRIMARY KEY,
    payer_id        text   NOT NULL,
    payee_kind      text   NOT NULL CHECK (payee_kind IN ('operator', 'player')),
    payee_player_id text   NOT NULL,
    amount          bigint NOT NULL CHECK (amount > 0),
    purpose         text   NOT NULL,
    status          text   NOT NULL CHECK (status IN ('placed', 'rejected', 'settled', 'released')),
    reject_reason   text   NOT NULL,
    CHECK ((status = 'rejected') = (reject_reason <> '')),
    CHECK ((payee_kind = 'player') = (payee_player_id <> ''))
);

-- 通貨の移動の記録。追記だけを行う
CREATE TABLE ledger_entries (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    from_account bigint      NOT NULL REFERENCES accounts (id),
    to_account   bigint      NOT NULL REFERENCES accounts (id),
    amount       bigint      NOT NULL CHECK (amount > 0),
    reason       text        NOT NULL,
    hold_id      uuid        UNIQUE REFERENCES holds (id),
    event_id     uuid        NOT NULL UNIQUE,
    occurred_at  timestamptz NOT NULL,
    CHECK (from_account <> to_account)
);
CREATE INDEX ledger_entries_from ON ledger_entries (from_account, id);
CREATE INDEX ledger_entries_to ON ledger_entries (to_account, id);
-- 初期資金の発行が1人1回であることを保証する
CREATE UNIQUE INDEX ledger_entries_single_starter ON ledger_entries (to_account) WHERE reason = 'starter_funds';

-- +goose Down
DROP TABLE ledger_entries;
DROP TABLE holds;
DROP TABLE accounts;
