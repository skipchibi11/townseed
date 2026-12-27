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

// TestMain は、すべてのテストが動かした後の口座と台帳を照合する。
func TestMain(m *testing.M) {
	code := m.Run()
	if err := checkLedger(); err != nil {
		fmt.Println("FAIL: ledger:", err)
		code = 1
	}
	os.Exit(code)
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
		got, err := compose("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "wallet", "-tAc", query)
		if err != nil {
			return err
		}
		if got != "0" {
			return fmt.Errorf("%s = %s, want 0", what, got)
		}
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

	const limit = 90 * time.Second // 30秒待ってからの再送を含む
	for _, url := range []string{market + "/v1/orders/" + moving, market + "/v1/orders/" + paying, land + "/v1/purchases/" + purchase} {
		within(t, limit, url+" completed", func() bool { return status(t, buyer, url) == "completed" })
	}
	within(t, limit, "listing withdrawn", func() bool { return listing(t, seller, potato)["status"] == "withdrawn" })
	within(t, limit, "listing open after recovery", func() bool { return listing(t, seller, carrot)["status"] == "open" })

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
