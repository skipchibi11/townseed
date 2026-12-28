//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"
)

// compose は、E2E専用の環境だけを操作する。
func compose(args ...string) (string, error) {
	command := exec.Command("docker", append([]string{"compose", "--project-name", "townseed-e2e", "--env-file", "tests/e2e/e2e.env"}, args...)...)
	command.Dir = "../.."
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker compose %v: %w\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output)), nil
}

// TestMain は、すべてのテストが動かした後の口座と台帳、製造と販売の記録、街の様子、人口の記録、土地の売買、参考地価、住宅と家賃を照合する。
func TestMain(m *testing.M) {
	code := m.Run()
	// 読むだけで互いに影響しないため、同時に照合する
	var wg sync.WaitGroup
	var mu sync.Mutex
	for name, check := range map[string]func() error{"ledger": checkLedger, "facilities": checkFacilities, "scenery": checkScenery, "population": checkPopulation, "land": checkLand, "prices": checkPrices, "housing": checkHousing} {
		wg.Go(func() {
			err := check()
			if err == nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			fmt.Printf("FAIL: %s: %v\n", name, err)
			code = 1
		})
	}
	wg.Wait()
	os.Exit(code)
}

// psql は、テストの確認のためだけに、サービスのデータベースを直接読む。
func psql(database, query string) (string, error) {
	return compose("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", database, "-tAc", query)
}

func checkLedger() error {
	for what, query := range map[string]string{
		"残高の合計": "SELECT coalesce(sum(balance), 0) FROM accounts",
		"台帳と残高が一致しない口座の数": `SELECT count(*) FROM accounts a WHERE balance <>
			(SELECT coalesce(sum(CASE WHEN to_account = a.id THEN amount ELSE -amount END), 0)
			 FROM ledger_entries WHERE a.id IN (from_account, to_account))`,
		"終わっていない確保の数":   "SELECT count(*) FROM holds WHERE status = 'placed'",
		"確保中の金額が残る口座の数": "SELECT count(*) FROM accounts WHERE held <> 0",
	} {
		got, err := psql("wallet", query)
		if err != nil {
			return err
		}
		if got != "0" {
			return fmt.Errorf("%s = %s, want 0", what, got)
		}
	}
	return nil
}

// checkFacilities は、製造と販売の記録が、在庫と台帳に1件ずつ対応することを確かめる。
func checkFacilities() error {
	// 完成の記録がない入庫は、テストがPub/Subへ直接送ったもの
	runs, err := psql("production", "SELECT coalesce(string_agg(id::text, ','), '') FROM runs WHERE status = 'completed'")
	if err != nil {
		return err
	}
	type source struct{ database, query string }
	for what, pair := range map[string][2]source{
		"終わっていない製造": {
			{"production", "SELECT count(*) FROM runs WHERE status NOT IN ('completed', 'rejected')"}, {"production", "SELECT 0"}},
		"終わっていない販売": {
			{"shop", "SELECT count(*) FROM sales WHERE status NOT IN ('completed', 'cancelled')"}, {"shop", "SELECT 0"}},
		"在庫と入出庫の履歴が一致しない品目": {
			{"inventory", `SELECT count(*) FROM stocks s WHERE on_hand <> (SELECT coalesce(sum(quantity), 0) FROM stock_movements m
				WHERE m.player_id = s.player_id AND m.item_id = s.item_id)`}, {"inventory", "SELECT 0"}},
		"製造の完成と入庫": {
			{"production", "SELECT id, player_id, recipe, output FROM runs WHERE status = 'completed' ORDER BY id"},
			{"inventory", "SELECT id, player_id, item_id, quantity FROM receipts WHERE id = ANY('{" + runs + "}') ORDER BY id"}},
		"製造の開始と材料の出庫": {
			{"production", "SELECT id, player_id FROM runs WHERE status = 'completed' ORDER BY id"},
			{"inventory", "SELECT id, player_id FROM issues WHERE id = ANY('{" + runs + "}') AND reject_reason = '' ORDER BY id"}},
		"販売と出庫": {
			{"shop", "SELECT id, display_id, quantity FROM sales WHERE status = 'completed' ORDER BY id"},
			{"inventory", "SELECT id, reservation_id, quantity FROM reserved_issues ORDER BY id"}},
		"販売と台帳": {
			{"shop", "SELECT id, player_id, total, total / 10 FROM sales WHERE status = 'completed' ORDER BY id"},
			{"wallet", `SELECT h.id, h.payee_player_id, e.amount,
				(SELECT coalesce(sum(amount), 0) FROM ledger_entries WHERE hold_id = h.id AND reason = 'sales_tax')
				FROM holds h JOIN ledger_entries e ON e.hold_id = h.id AND e.reason = h.purpose
				WHERE h.payer_kind = 'residents' AND h.purpose <> 'house_rent' AND h.status = 'settled' ORDER BY h.id`}},
		"買い物と販売": {
			{"shop", "SELECT id, bought FROM purchases WHERE bought IS NOT NULL ORDER BY id"},
			{"shop", `SELECT p.id, coalesce(sum(s.quantity) FILTER (WHERE s.status = 'completed'), 0) FROM purchases p
				LEFT JOIN sales s ON s.purchase_id = p.id WHERE p.bought IS NOT NULL GROUP BY 1 ORDER BY 1`}},
	} {
		var got [2]string
		for i, s := range pair {
			if got[i], err = psql(s.database, s.query); err != nil {
				return err
			}
		}
		if got[0] == "" || got[0] != got[1] {
			return fmt.Errorf("%s:\n%s\n--- want ---\n%s", what, got[0], got[1])
		}
	}
	return nil
}

// checkScenery は、Townが持つ街の様子が、担当サービスの今の状態に一致することを確かめる。
func checkScenery() error {
	for what, pair := range map[string][2]string{
		"畑": {"farm", `SELECT f.parcel_id, p.crop, p.started_at, p.matures_at, f.version FROM fields f
			LEFT JOIN plantings p ON p.field_id = f.id AND p.status = 'growing' WHERE NOT f.removed ORDER BY 1`},
		"加工場": {"production", `SELECT parcel_id, EXISTS (SELECT 1 FROM runs WHERE workshop_id = w.id AND status IN ('in_progress', 'storing')), version
			FROM workshops w WHERE status IN ('paying', 'ready') ORDER BY 1`},
		"店舗": {"shop", `SELECT parcel_id, EXISTS (SELECT 1 FROM displays WHERE shop_id = s.id AND status IN ('open', 'withdrawing')),
			(SELECT count(*) FROM sales JOIN displays d ON d.id = display_id WHERE d.shop_id = s.id AND sales.status = 'completed'), version
			FROM shops s WHERE status IN ('paying', 'ready') ORDER BY 1`},
		"人口": {"population", "SELECT population, date + 1 FROM days ORDER BY date DESC LIMIT 1"},
	} {
		copied := map[string]string{
			"畑":   "SELECT parcel_id, crop, started_at, matures_at, version FROM fields WHERE NOT removed ORDER BY 1",
			"加工場": "SELECT parcel_id, working, version FROM workshops WHERE NOT removed ORDER BY 1",
			"店舗":  "SELECT parcel_id, stocked, visits, version FROM shops WHERE NOT removed ORDER BY 1",
			"人口":  "SELECT population, version FROM population",
		}[what]
		var want, got string
		for range 50 { // 最後の通知が届くのを待つ
			var err error
			if want, err = psql(pair[0], pair[1]); err != nil {
				return err
			}
			if got, err = psql("town", copied); err != nil {
				return err
			}
			if got == want {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if got == "" || got != want {
			return fmt.Errorf("%s:\n%s\n--- want ---\n%s", what, got, want)
		}
	}
	return nil
}

// checkPopulation は、日ごとの記録に抜けがなく、発行がWalletの記録と台帳に1件ずつ対応することを確かめる。
func checkPopulation() error {
	gaps, err := psql("population", "SELECT max(date) - min(date) + 1 - count(*) FROM days")
	if err != nil {
		return err
	}
	if gaps != "0" {
		return fmt.Errorf("抜けている日の数 = %s", gaps)
	}
	// 直近の日は、まだ結果を待っていることがある
	last, err := psql("population", "SELECT max(date) - 5 FROM days")
	if err != nil {
		return err
	}
	waiting, err := psql("population", "SELECT count(*) FROM days WHERE issued IS NULL AND date <= "+last)
	if err != nil {
		return err
	}
	if waiting != "0" {
		return fmt.Errorf("結果が届いていない発行の数 = %s", waiting)
	}
	want, err := psql("population", "SELECT allowance_id, population * 30, issued FROM days WHERE date <= "+last+" ORDER BY 1")
	if err != nil {
		return err
	}
	// IDは時刻の順に大きくなるため、最後のIDまでを比べる
	rows := strings.Split(want, "\n")
	id, _, _ := strings.Cut(rows[len(rows)-1], "|")
	got, err := psql("wallet", "SELECT id, amount, issued FROM allowances WHERE id <= '"+id+"' ORDER BY 1")
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("発行:\n%s\n--- want ---\n%s", got, want)
	}
	// 買い物は、その日の需要と、Shopの答えに一致する
	for what, query := range map[string]string{
		"買い物の合計と一致しない日の数": `SELECT count(*) FROM days d WHERE (wanted, bought) <>
			(SELECT coalesce(sum(wanted), 0), coalesce(sum(bought), 0) FROM purchases p WHERE p.date = d.date AND p.bought IS NOT NULL)`,
		"需要と一致しないまま終わった日の数": "SELECT count(*) FROM days WHERE date < (SELECT max(date) FROM days) AND (hours <> 24 OR wanted <> population)",
	} {
		if got, err := psql("population", query); err != nil || got != "0" {
			return fmt.Errorf("%s = %s, want 0: %w", what, got, err)
		}
	}
	asked, err := psql("population", "SELECT id, bought FROM purchases WHERE bought IS NOT NULL ORDER BY id")
	if err != nil {
		return err
	}
	rows = strings.Split(asked, "\n")
	id, _, _ = strings.Cut(rows[len(rows)-1], "|")
	if got, err := psql("shop", "SELECT id, bought FROM purchases WHERE id <= '"+id+"' ORDER BY id"); err != nil || got != asked {
		return fmt.Errorf("買い物:\n%s\n--- want ---\n%s\n%w", got, asked, err)
	}
	mismatched, err := psql("wallet", `SELECT count(*) FROM allowances a WHERE issued <>
		(SELECT coalesce(sum(amount), 0) FROM ledger_entries WHERE allowance_id = a.id)`)
	if err != nil {
		return err
	}
	if mismatched != "0" {
		return fmt.Errorf("台帳と一致しない発行の数 = %s", mismatched)
	}
	return nil
}

func account(t *testing.T, token string) object {
	t.Helper()
	_, body := request(t, token, "GET", wallet+"/v1/account", nil)
	return body
}

func placeListing(t *testing.T, token, item string, price, quantity int) string {
	t.Helper()
	return expect(t, 202, token, "POST", market+"/v1/listings", object{"item": item, "unitPrice": price, "quantity": quantity},
		"Idempotency-Key", uuid.New().String())["id"].(string)
}

func listing(t *testing.T, seller, id string) object {
	t.Helper()
	for _, l := range expect(t, 200, seller, "GET", market+"/v1/listings/mine", nil)["listings"].([]any) {
		if l := l.(object); l["id"] == id {
			return l
		}
	}
	return nil
}

func placeOrder(t *testing.T, token, listing string, quantity int) string {
	t.Helper()
	return expect(t, 202, token, "POST", market+"/v1/listings/"+listing+"/orders", object{"quantity": quantity},
		"Idempotency-Key", uuid.New().String())["id"].(string)
}

func status(t *testing.T, token, url string) any {
	t.Helper()
	return expect(t, 200, token, "GET", url, nil)["status"]
}

// lastParcelForSale は、先頭から買うTestParcelPurchaseと重ならないよう、最後の区画を返す。
func lastParcelForSale(t *testing.T, token string) (id string) {
	t.Helper()
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p := p.(object); p["price"] != nil {
			id = p["id"].(string)
		}
	}
	return id
}

// 取引の途中で進行役も相手も落ち、配信中の依頼が失われても、復旧後に最後まで1回だけ進む。
// 全サービスを巻き込むため、t.Parallelを付けず、ほかのテストより先に終わらせる。
func TestRecovery(t *testing.T) {
	seller, _ := setUp(t, "judy-"+uuid.New().String()[:8])
	buyer, _ := setUp(t, "kevin-"+uuid.New().String()[:8])
	for _, token := range []string{seller, buyer} {
		eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	}
	run := func(args ...string) {
		t.Helper()
		if _, err := compose(args...); err != nil {
			t.Fatal(err)
		}
	}
	wheat := placeListing(t, seller, "wheat_seed", 100, 3)
	tomato := placeListing(t, seller, "tomato_seed", 100, 3)
	potato := placeListing(t, seller, "potato_seed", 100, 3)
	for _, id := range []string{wheat, tomato, potato} {
		eventually(t, "listing open", func() bool { return listing(t, seller, id)["status"] == "open" })
	}

	// Inventoryの停止中: 商品の移転、引当の解除、新しい引当を待つ
	run("kill", "inventory")
	moving := placeOrder(t, buyer, wheat, 2)
	eventually(t, "funds held", func() bool { return status(t, buyer, market+"/v1/orders/"+moving) == "funds_held" })
	expect(t, 202, seller, "POST", market+"/v1/listings/"+potato+"/withdrawal", nil)
	carrot := placeListing(t, seller, "carrot_seed", 100, 1)
	// Walletの停止中: 代金の確保を待つ
	run("kill", "wallet")
	paying := placeOrder(t, buyer, tomato, 1)
	parcel := lastParcelForSale(t, buyer)
	purchase := expect(t, 202, buyer, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "farmland"}, "Idempotency-Key", uuid.New().String())["id"].(string)

	// 依頼がOutboxからPub/Subへ送られるのを待ってから落とす。Emulatorは保存しないため、依頼は失われる
	time.Sleep(2 * time.Second)
	for url, want := range map[string]string{
		market + "/v1/orders/" + moving: "funds_held", market + "/v1/orders/" + paying: "pending", land + "/v1/purchases/" + purchase: "pending",
	} {
		if got := status(t, buyer, url); got != want {
			t.Fatalf("%s before the crash = %v, want %s", url, got, want)
		}
	}
	run("kill", "market", "land", "pubsub")
	run("up", "--detach", "--wait", "--no-build")

	for _, url := range []string{market + "/v1/orders/" + moving, market + "/v1/orders/" + paying, land + "/v1/purchases/" + purchase} {
		within(t, recovery, url+" completed", func() bool { return status(t, buyer, url) == "completed" })
	}
	within(t, recovery, "listing withdrawn", func() bool { return listing(t, seller, potato)["status"] == "withdrawn" })
	within(t, recovery, "listing open after recovery", func() bool { return listing(t, seller, carrot)["status"] == "open" })

	// 再送が二重に処理される場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if a, b := account(t, seller), account(t, buyer); a["balance"] != 1300.0 || b["balance"] != 200.0 || b["held"] != 0.0 {
		t.Fatalf("after recovery: seller %v, buyer %v", a, b)
	}
	for item, want := range map[string][2]float64{"wheat_seed": {1, 5}, "tomato_seed": {2, 4}, "potato_seed": {3, 3}, "carrot_seed": {3, 3}} {
		if a, b := stocks(t, seller)[item], stocks(t, buyer)[item]; a != want[0] || b != want[1] {
			t.Errorf("%s after recovery: seller %v, buyer %v, want %v", item, a, b, want)
		}
	}
}

// 別々のプレイヤーが最後の1個と1区画を奪い合っても、1人だけが手に入れ、ほかの人は操作も参照もできない。
func TestContention(t *testing.T) {
	t.Parallel()
	seller, _ := setUp(t, "laura-"+uuid.New().String()[:8])
	buyers := make([]string, 3)
	for i := range buyers {
		buyers[i], _ = setUp(t, fmt.Sprintf("rival%d-%s", i, uuid.New().String()[:8]))
		eventually(t, "starter funds", func() bool { return account(t, buyers[i])["balance"] == 1000.0 })
	}
	goods := placeListing(t, seller, "strawberry_seed", 100, 1)
	eventually(t, "listing open", func() bool { return listing(t, seller, goods)["status"] == "open" })
	parcel := lastParcelForSale(t, seller)

	// race は全員で同時に要求し、受け付けられた1人と、手続きのURLを返す。
	race := func(url string, body any, result string) (winner int, accepted string) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		wins := 0
		for i, token := range buyers {
			wg.Go(func() {
				code, response := request(t, token, "POST", url, body, "Idempotency-Key", uuid.New().String())
				mu.Lock()
				defer mu.Unlock()
				if code == 202 {
					wins++
					winner, accepted = i, result+response["id"].(string)
				} else if code != 409 {
					t.Errorf("%s = %d %v", url, code, response)
				}
			})
		}
		wg.Wait()
		if wins != 1 {
			t.Fatalf("%s was accepted %d times, want 1", url, wins)
		}
		return winner, accepted
	}
	orderWinner, order := race(market+"/v1/listings/"+goods+"/orders", object{"quantity": 1}, market+"/v1/orders/")
	parcelWinner, purchase := race(land+"/v1/parcels/"+parcel+"/purchases", object{"use": "farmland"}, land+"/v1/purchases/")
	eventually(t, "order completed", func() bool { return status(t, buyers[orderWinner], order) == "completed" })
	eventually(t, "purchase completed", func() bool { return status(t, buyers[parcelWinner], purchase) == "completed" })

	for i, token := range buyers {
		balance, seeds := 1000.0, 3.0
		if i == orderWinner {
			balance, seeds = balance-100, seeds+1
		} else {
			expect(t, 404, token, "GET", order, nil)
		}
		if i == parcelWinner {
			balance -= 500
		} else {
			expect(t, 404, token, "GET", purchase, nil)
		}
		if got := account(t, token); got["balance"] != balance || got["held"] != 0.0 {
			t.Errorf("buyer %d: %v, want %v", i, got, balance)
		}
		if got := stocks(t, token)["strawberry_seed"]; got != seeds {
			t.Errorf("buyer %d has %v seeds, want %v", i, got, seeds)
		}
		expect(t, 403, token, "POST", market+"/v1/listings/"+goods+"/withdrawal", nil)
	}
	if got := listing(t, seller, goods); got["status"] != "sold_out" || got["remaining"] != 0.0 {
		t.Errorf("listing = %v", got)
	}
}
