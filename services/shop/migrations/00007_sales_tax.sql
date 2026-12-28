-- +goose Up
-- 代金のうち、運営が受け取る売上税。途中の販売を同じ内容で再送できるよう、売れた時点の額を残す。
-- これまでの販売には税がない。docs/adr/0019-sales-tax.md を参照
ALTER TABLE sales ADD COLUMN tax bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT sales_tax_check CHECK (tax >= 0 AND tax < total);
ALTER TABLE sales ALTER COLUMN tax DROP DEFAULT;

-- +goose Down
ALTER TABLE sales DROP COLUMN tax;
