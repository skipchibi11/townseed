-- +goose Up
-- 住民の口座。街全体で1つで、残高は負にならない
ALTER TABLE accounts DROP CONSTRAINT accounts_kind_check,
    ADD CONSTRAINT accounts_kind_check CHECK (kind IN ('operator', 'player', 'residents'));
DROP INDEX accounts_single_operator;
CREATE UNIQUE INDEX accounts_single_shared ON accounts (kind) WHERE kind <> 'player';
INSERT INTO accounts (kind) VALUES ('residents');

-- 住民も支払う側になれるようにする
ALTER TABLE holds RENAME COLUMN payer_id TO payer_player_id;
ALTER TABLE holds ADD COLUMN payer_kind text NOT NULL DEFAULT 'player' CHECK (payer_kind IN ('player', 'residents')),
    ADD CONSTRAINT holds_payer_check CHECK ((payer_kind = 'player') = (payer_player_id <> ''));
ALTER TABLE holds ALTER COLUMN payer_kind DROP DEFAULT;

-- 運営が住民の口座へ発行した記録。再送に同じ結果を返す
CREATE TABLE allowances (
    id            uuid   PRIMARY KEY,
    amount        bigint NOT NULL CHECK (amount > 0),        -- 依頼された金額
    balance_limit bigint NOT NULL CHECK (balance_limit > 0), -- 発行後の残高の上限
    issued        bigint NOT NULL CHECK (issued BETWEEN 0 AND amount)
);
ALTER TABLE ledger_entries ADD COLUMN allowance_id uuid UNIQUE REFERENCES allowances (id),
    DROP CONSTRAINT ledger_entries_single_source,
    ADD CONSTRAINT ledger_entries_single_source CHECK (num_nonnulls(hold_id, payout_id, allowance_id) <= 1);

-- +goose Down
-- 住民が関わる台帳が残っていれば、失敗して元に戻る
DELETE FROM accounts WHERE kind = 'residents';
ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_single_source,
    DROP COLUMN allowance_id,
    ADD CONSTRAINT ledger_entries_single_source CHECK (hold_id IS NULL OR payout_id IS NULL);
DROP TABLE allowances;
ALTER TABLE holds DROP CONSTRAINT holds_payer_check, DROP COLUMN payer_kind;
ALTER TABLE holds RENAME COLUMN payer_player_id TO payer_id;
DROP INDEX accounts_single_shared;
CREATE UNIQUE INDEX accounts_single_operator ON accounts (kind) WHERE kind = 'operator';
ALTER TABLE accounts DROP CONSTRAINT accounts_kind_check,
    ADD CONSTRAINT accounts_kind_check CHECK (kind IN ('operator', 'player'));
