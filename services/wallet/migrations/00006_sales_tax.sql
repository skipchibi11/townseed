-- +goose Up
-- 金額のうち、支払いと同時に、受け取ったプレイヤーから運営が回収する売上税。docs/adr/0019-sales-tax.md を参照
ALTER TABLE holds ADD COLUMN tax bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT holds_tax_check CHECK (tax >= 0 AND tax < amount AND (tax = 0 OR payee_kind = 'player'));
ALTER TABLE holds ALTER COLUMN tax DROP DEFAULT;
-- 1つの支払いが、代金と税の2行になる。どちらも1回だけであることを保証する
ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_hold_id_key,
    DROP CONSTRAINT ledger_entries_event_id_key,
    ADD CONSTRAINT ledger_entries_single_hold UNIQUE (hold_id, reason),
    ADD CONSTRAINT ledger_entries_single_event UNIQUE (event_id, reason);

-- +goose Down
-- 税の台帳が残っていれば、下の制約に反して止まる
ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_single_event,
    DROP CONSTRAINT ledger_entries_single_hold,
    ADD CONSTRAINT ledger_entries_event_id_key UNIQUE (event_id),
    ADD CONSTRAINT ledger_entries_hold_id_key UNIQUE (hold_id);
ALTER TABLE holds DROP COLUMN tax;
