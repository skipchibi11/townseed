-- +goose Up
-- 住民の買い物。idは依頼元が決める
CREATE TABLE purchases (
    id     uuid   PRIMARY KEY,
    bought bigint CHECK (bought >= 0) -- 買えた数。代金を確保できるか決まるまではnull
);

-- 街の客が日ごとに棚を回る販売をやめ、住民の買い物ごとに記録する。日付ごとの1件の制約は、買い物ごとに変える
ALTER TABLE sales ADD COLUMN purchase_id uuid REFERENCES purchases (id);
ALTER TABLE sales DROP CONSTRAINT sales_display_id_date_key;
ALTER TABLE sales DROP CONSTRAINT sales_status_check;
ALTER TABLE sales ADD CONSTRAINT sales_status_check CHECK (status IN ('holding', 'issuing', 'paying', 'completed', 'cancelled'));
-- 街の客への販売は支払い方が違うため、途中のものが残っていれば、失わないようにここで止める
ALTER TABLE sales ADD CONSTRAINT sales_purchase_check CHECK (purchase_id IS NOT NULL OR status = 'completed');
CREATE UNIQUE INDEX sales_single ON sales (purchase_id, display_id);
CREATE INDEX sales_of_display ON sales (display_id);
DROP INDEX sales_unfinished;
CREATE INDEX sales_unfinished ON sales (requested_at) WHERE status IN ('holding', 'issuing', 'paying');

DROP INDEX displays_visitable;
ALTER TABLE displays DROP COLUMN visited_date;
CREATE INDEX displays_cheapest ON displays (item_id, unit_price, id) WHERE status = 'open' AND remaining > 0;

-- +goose Down
DROP INDEX displays_cheapest;
ALTER TABLE displays ADD COLUMN visited_date bigint NOT NULL DEFAULT 0;
ALTER TABLE displays ALTER COLUMN visited_date DROP DEFAULT;
CREATE INDEX displays_visitable ON displays (visited_date) WHERE status = 'open' AND remaining > 0;
DROP INDEX sales_unfinished;
DROP INDEX sales_of_display;
-- 住民への販売が残っていれば、下の制約に反して止まる
ALTER TABLE sales DROP COLUMN purchase_id;
ALTER TABLE sales DROP CONSTRAINT sales_status_check;
ALTER TABLE sales ADD CONSTRAINT sales_status_check CHECK (status IN ('issuing', 'paying', 'completed'));
ALTER TABLE sales ADD CONSTRAINT sales_display_id_date_key UNIQUE (display_id, date);
CREATE INDEX sales_unfinished ON sales (requested_at) WHERE status IN ('issuing', 'paying');
DROP TABLE purchases;
