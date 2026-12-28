//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"time"
)

// checkPrices は、参考地価が、担当サービスの今の設備、住宅、人口から計算した値に一致し、Shopの複製にも届いていることを確かめる。
func checkPrices() error {
	var want, got, copied string
	for range 50 { // 次の日の計算と、最後の通知が届くのを待つ
		var facilities []string
		for database, table := range map[string]string{"production": "workshops", "shop": "shops"} {
			ids, err := psql(database, "SELECT parcel_id FROM "+table+" WHERE status IN ('paying', 'ready')")
			if err != nil {
				return err
			}
			facilities = append(facilities, strings.Fields(ids)...)
		}
		houses, err := psql("building", "SELECT coalesce(string_agg(parcel_id::text, ','), '') FROM houses WHERE status = 'completed'")
		if err != nil {
			return err
		}
		bonus, err := psql("population", `SELECT CASE WHEN population < 50 THEN 0 WHEN population < 150 THEN 10 WHEN population < 400 THEN 20 ELSE 30 END
			FROM days ORDER BY date DESC LIMIT 1`)
		if err != nil {
			return err
		}
		if want, err = psql("land", fmt.Sprintf(`WITH facilities AS (SELECT x, y FROM unnest('{%s}'::uuid[]) AS id JOIN parcels USING (id)),
			houses AS (SELECT x, y FROM unnest('{%s}'::uuid[]) AS id JOIN parcels USING (id))
			SELECT id, 500 * (100 + %s + CASE WHEN x IN (7, 9) THEN 10 ELSE 0 END
				+ least(50, 5 * (SELECT count(*) FROM facilities f WHERE greatest(abs(f.x - p.x), abs(f.y - p.y)) IN (1, 2)))
				+ least(30, 3 * (SELECT count(*) FROM houses h WHERE greatest(abs(h.x - p.x), abs(h.y - p.y)) IN (1, 2)))) / 100
			FROM parcels p WHERE terrain = 'plain' ORDER BY id`, strings.Join(facilities, ","), houses, bonus)); err != nil {
			return err
		}
		if got, err = psql("land", "SELECT parcel_id, price FROM reference_prices ORDER BY 1"); err != nil {
			return err
		}
		if copied, err = psql("shop", "SELECT parcel_id, price FROM reference_prices ORDER BY 1"); err != nil {
			return err
		}
		if len(facilities) == 0 {
			return fmt.Errorf("設備がなく、地価を確かめられない")
		}
		if got == want && copied == want {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("参考地価:\n%s\n--- Shopの複製 ---\n%s\n--- want ---\n%s", got, copied, want)
}
