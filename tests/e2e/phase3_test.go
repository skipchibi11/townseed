//go:build e2e

package e2e

import (
	"encoding/json"
	"maps"
	"sync"
	"testing"
	"time"
	"uuid"
)

// buyBusinessParcel は、販売中の区画をほぼ等分した位置から1つを商工業地として買う。
// 同時に進むほかのテストは先頭と末尾の区画を買うため、テストごとに違う位置を選ぶ。
func buyBusinessParcel(t *testing.T, token string, divisor int) string {
	t.Helper()
	parcel := parcelForSale(t, token, divisor)
	expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "business"}, "Idempotency-Key", uuid.New().String())
	return parcel
}

// parcelForSale は、販売中の区画を等分した位置から1つを返す。
func parcelForSale(t *testing.T, token string, divisor int) string {
	t.Helper()
	var forSale []string
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p := p.(object); p["price"] != nil {
			forSale = append(forSale, p["id"].(string))
		}
	}
	return forSale[len(forSale)/divisor]
}

// installShop は店舗を設置し、使えるようになるまで待つ。
func installShop(t *testing.T, token, parcel string) (id string) {
	t.Helper()
	eventually(t, "shop installation accepted", func() bool {
		code, body := request(t, token, "POST", shop+"/v1/shops", object{"parcelId": parcel}, "Idempotency-Key", uuid.New().String())
		id, _ = body["id"].(string)
		return code == 202
	})
	eventually(t, "shop ready", func() bool {
		return expect(t, 200, token, "GET", shop+"/v1/shops", nil)["shops"].([]any)[0].(object)["status"] == "ready"
	})
	return id
}

// installWorkshop は加工場を設置し、使えるようになるまで待つ。
func installWorkshop(t *testing.T, token, parcel string) (id string) {
	t.Helper()
	eventually(t, "workshop installation accepted", func() bool {
		code, body := request(t, token, "POST", production+"/v1/workshops", object{"parcelId": parcel}, "Idempotency-Key", uuid.New().String())
		id, _ = body["id"].(string)
		return code == 202
	})
	eventually(t, "workshop ready", func() bool {
		return expect(t, 200, token, "GET", production+"/v1/workshops", nil)["workshops"].([]any)[0].(object)["status"] == "ready"
	})
	return id
}

func startRun(t *testing.T, token, workshop, recipe string, batches int) (id string) {
	t.Helper()
	return expect(t, 202, token, "POST", production+"/v1/workshops/"+workshop+"/runs", object{"recipe": recipe, "batches": batches},
		"Idempotency-Key", uuid.New().String())["id"].(string)
}

// receive は、栽培や製造を待たずに在庫を増やす。
func receive(t *testing.T, name, token, item string, quantity int) {
	t.Helper()
	before := stocks(t, token)[item]
	receipt := uuid.New().String()
	event, _ := json.Marshal(object{
		"eventId": uuid.New().String(), "eventType": "inventory.receipt_requested.v1", "occurredAt": time.Now().UTC(),
		"aggregateId": receipt, "correlationId": uuid.New().String(),
		"data": object{"receiptId": receipt, "ownerId": "dev-" + name, "item": item, "quantity": quantity},
	})
	publish(t, "inventory-commands", receipt, event)
	eventually(t, item+" in stock", func() bool { return stocks(t, token)[item] == before+float64(quantity) })
}

// placeDisplay は棚に商品を並べる。
func placeDisplay(t *testing.T, token, shopID string, shelf int, item string, price, quantity int) string {
	t.Helper()
	return expect(t, 202, token, "POST", shop+"/v1/shops/"+shopID+"/displays",
		object{"shelf": shelf, "item": item, "unitPrice": price, "quantity": quantity}, "Idempotency-Key", uuid.New().String())["id"].(string)
}

// display は、最初の店舗から棚の商品を探す。Shopが止まっているか、なければnilを返す。
func display(t *testing.T, token, id string) object {
	t.Helper()
	code, body := request(t, token, "GET", shop+"/v1/shops", nil)
	if code != 200 {
		return nil
	}
	for _, d := range body["shops"].([]any)[0].(object)["displays"].([]any) {
		if d := d.(object); d["id"] == id {
			return d
		}
	}
	return nil
}

// 商工業地を買い、加工場を設置し、育てた小麦を小麦粉とパンにして、市場と店舗で売る。
// 製造中にProductionが止まって期限を過ぎても、復旧後に1回だけ在庫に入る。
func TestProduction(t *testing.T) {
	t.Parallel()
	token, field := setUp(t, "miller-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })

	parcel := buyBusinessParcel(t, token, 2)

	workshop := installWorkshop(t, token, parcel)
	eventually(t, "payments settled", func() bool {
		a := account(t, token)
		return a["balance"] == 300.0 && a["held"] == 0.0
	})

	run := func(id string) any { return status(t, token, production+"/v1/runs/"+id) }

	missing := startRun(t, token, workshop, "flour", 1)
	eventually(t, "run without wheat rejected", func() bool { return run(missing) == "rejected" })

	expect(t, 202, token, "POST", farm+"/v1/fields/"+field+"/plantings", object{"crop": "wheat"}, "Idempotency-Key", uuid.New().String())
	eventually(t, "wheat harvested", func() bool {
		id, _ := planting(t, token)["id"].(string)
		code, _ := request(t, token, "POST", farm+"/v1/plantings/"+id+"/harvest", nil)
		return code == 200
	})
	eventually(t, "wheat in stock", func() bool { return stocks(t, token)["wheat"] == 9 })

	flour := startRun(t, token, workshop, "flour", 1)
	eventually(t, "flour finished", func() bool { return run(flour) == "completed" })
	if got := stocks(t, token); got["wheat"] != 3 || got["flour"] != 3 {
		t.Fatalf("stocks = %v", got)
	}

	bread := startRun(t, token, workshop, "bread", 1)
	eventually(t, "bread started", func() bool { return run(bread) != "awaiting_materials" })
	if _, err := compose("kill", "production"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second) // ゲーム内の2日。製造は1日で終わる
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "production"); err != nil {
		t.Fatal(err)
	}
	within(t, recovery, "bread finished after the restart", func() bool {
		code, body := request(t, token, "GET", production+"/v1/runs/"+bread, nil)
		return code == 200 && body["status"] == "completed"
	})
	if got := stocks(t, token); got["flour"] != 0 || got["bread"] != 3 {
		t.Fatalf("stocks = %v", got)
	}

	id := placeListing(t, token, "bread", 40, 1)
	within(t, recovery, "bread listed", func() bool { return listing(t, token, id)["status"] == "open" })

	sold := placeDisplay(t, token, installShop(t, token, parcel), 1, "bread", 40, 2)
	within(t, recovery, "bread sold to residents", func() bool { return display(t, token, sold)["status"] == "sold_out" })
	within(t, recovery, "proceeds received", func() bool { return account(t, token)["balance"] == 172.0 }) // 80シードの売り上げから、10%の売上税を引いた額
	if n := stocks(t, token)["bread"]; n != 1 {
		t.Fatalf("bread = %v, want 1", n)
	}
}

// 住民は安い棚から買う。販売中にShopが止まって日付が変わっても、復旧後に過ぎた分が1回だけ売れる。
// 売れた数と代金は、在庫、残高、台帳に一致する。
// Shopを使うTestProductionと重ならないよう、t.Parallelを付けない。
func TestShop(t *testing.T) {
	name := "baker-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	other := login(t, "thief-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	id := installShop(t, token, buyBusinessParcel(t, token, 3))

	// 製造を待たずに、多くのパンを在庫に入れる
	receive(t, name, token, "bread", 1006)

	expect(t, 403, other, "POST", shop+"/v1/shops/"+id+"/displays", object{"shelf": 1, "item": "bread", "unitPrice": 1, "quantity": 1}, "Idempotency-Key", uuid.New().String())
	cheap := placeDisplay(t, token, id, 1, "bread", 10, 6)
	eventually(t, "cheap display open", func() bool { return display(t, token, cheap)["status"] == "open" })
	expensive := placeDisplay(t, token, id, 2, "bread", 40, 1000)
	if _, err := compose("kill", "shop"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second) // ゲーム内の3日
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "shop"); err != nil {
		t.Fatal(err)
	}
	within(t, recovery, "expensive display starts to sell", func() bool {
		d, c := display(t, token, expensive), display(t, token, cheap)
		if d == nil || c == nil {
			return false
		}
		if d["remaining"] != 1000.0 && c["remaining"] != 0.0 {
			t.Fatalf("sold from the expensive shelf first: %v, %v", c, d)
		}
		return d["remaining"].(float64) < 1000
	})
	expect(t, 403, other, "POST", shop+"/v1/displays/"+expensive+"/withdrawal", nil)
	expect(t, 202, token, "POST", shop+"/v1/displays/"+expensive+"/withdrawal", nil)
	within(t, recovery, "both displays closed", func() bool {
		return display(t, token, expensive)["status"] == "withdrawn" && display(t, token, cheap)["status"] == "sold_out"
	})

	remaining := display(t, token, expensive)["remaining"].(float64)
	revenue := 6*10 + (1000-remaining)*40
	tax := salesTax(t, name)
	within(t, recovery, "proceeds match the sales", func() bool { return account(t, token)["balance"] == 300+revenue-tax })
	// 二重に売れる場合に備え、次の日が過ぎるのを待ってから確認する
	time.Sleep(2 * time.Second)
	if a, n := account(t, token), stocks(t, token)["bread"]; a["balance"] != 300+revenue-tax || n != remaining {
		t.Fatalf("account = %v, bread = %v; want balance %v, bread %v", a, n, 300+revenue-tax, remaining)
	}
	var recorded, taxed float64
	for _, transaction := range expect(t, 200, token, "GET", wallet+"/v1/account/transactions", nil)["transactions"].([]any) {
		if transaction := transaction.(object); transaction["reason"] == "shop_sale" {
			recorded += transaction["amount"].(float64)
		} else if transaction["reason"] == "sales_tax" {
			taxed -= transaction["amount"].(float64)
		}
	}
	if recorded != revenue || taxed != tax || tax == 0 {
		t.Fatalf("ledger shows %v and tax %v, want %v and %v", recorded, taxed, revenue, tax)
	}
}

// 製造を同時に、または繰り返し求めても、材料と完成品は1回分だけ動く。
// 材料が一部でも足りなければ何も減らず、ほかのプレイヤーは加工場を使えない。
// Productionを止めるTestProductionと重ならないよう、t.Parallelを付けない。
func TestProductionContention(t *testing.T) {
	name := "cook-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	other := login(t, "thief-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	parcel := buyBusinessParcel(t, token, 4)
	workshop := installWorkshop(t, token, parcel)
	receive(t, name, token, "wheat", 24)
	receive(t, name, token, "potato", 6)
	receive(t, name, token, "carrot", 6)

	runs := production + "/v1/workshops/" + workshop + "/runs"
	var mu sync.Mutex
	var wg sync.WaitGroup
	accepted := map[string]bool{}
	same := uuid.New().String()
	for i := range 20 {
		key := same
		if i%2 == 0 {
			key = uuid.New().String()
		}
		wg.Go(func() {
			code, body := request(t, token, "POST", runs, object{"recipe": "flour", "batches": 1}, "Idempotency-Key", key)
			mu.Lock()
			defer mu.Unlock()
			if code == 202 {
				accepted[body["id"].(string)] = true
			} else if code != 409 {
				t.Errorf("start = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	// 遅れて届いた要求は、1回目が終わった後の新しい製造になりうる。どの製造も、ちょうど1回分だけ動く
	if len(accepted) == 0 {
		t.Fatal("no run was accepted")
	}
	for id := range accepted {
		eventually(t, "flour finished", func() bool { return status(t, token, production+"/v1/runs/"+id) == "completed" })
	}
	time.Sleep(time.Second) // 二重に処理される場合に備え、届くはずの時間を待つ
	made := float64(len(accepted))
	if got := stocks(t, token); got["wheat"] != 24-6*made || got["flour"] != 3*made {
		t.Fatalf("%v runs made %v", made, got)
	}

	// ニンジンは6個あるが、1個は市場に出しているため使えない
	listed := placeListing(t, token, "carrot", 100, 1)
	eventually(t, "carrot listed", func() bool { return listing(t, token, listed)["status"] == "open" })
	before := stocks(t, token)
	soup := startRun(t, token, workshop, "vegetable_soup", 2)
	eventually(t, "soup rejected", func() bool { return status(t, token, production+"/v1/runs/"+soup) == "rejected" })
	if after := stocks(t, token); !maps.Equal(before, after) {
		t.Fatalf("rejected run changed stocks from %v to %v", before, after)
	}

	// 同じ小麦を、製造と市場への出品で奪い合う
	remaining := int(before["wheat"])
	wg.Go(func() {
		if code, body := request(t, token, "POST", runs, object{"recipe": "flour", "batches": remaining / 6}, "Idempotency-Key", uuid.New().String()); code == 202 {
			soup = body["id"].(string)
		} else {
			t.Errorf("start = %d %v", code, body)
		}
	})
	wg.Go(func() {
		if code, body := request(t, token, "POST", market+"/v1/listings", object{"item": "wheat", "unitPrice": 10, "quantity": 1}, "Idempotency-Key", uuid.New().String()); code == 202 {
			listed = body["id"].(string)
		} else {
			t.Errorf("listing = %d %v", code, body)
		}
	})
	wg.Wait()
	eventually(t, "contention settled", func() bool {
		run, sale := status(t, token, production+"/v1/runs/"+soup), listing(t, token, listed)["status"]
		return run == "completed" && sale == "rejected" || run == "rejected" && sale == "open"
	})
	want := before["wheat"]
	if status(t, token, production+"/v1/runs/"+soup) == "completed" {
		want = 0
	}
	if got := stocks(t, token)["wheat"]; got != want {
		t.Fatalf("wheat after the contention = %v, want %v", got, want)
	}

	expect(t, 403, other, "POST", runs, object{"recipe": "flour", "batches": 1}, "Idempotency-Key", uuid.New().String())
	expect(t, 404, other, "GET", production+"/v1/runs/"+soup, nil)
	if seen := expect(t, 200, other, "GET", production+"/v1/workshops", nil)["workshops"].([]any); len(seen) != 0 {
		t.Fatalf("other player sees %v", seen)
	}
	for _, url := range []string{production + "/v1/workshops", shop + "/v1/shops"} {
		eventually(t, "installation by another player refused", func() bool {
			code, _ := request(t, other, "POST", url, object{"parcelId": parcel}, "Idempotency-Key", uuid.New().String())
			return code == 403
		})
	}
}

// 製造と販売の途中で進行役も相手も落ち、配信中の依頼が失われても、復旧後に最後まで1回だけ進む。
// 全サービスを巻き込むため、t.Parallelを付けない。
func TestFacilityRecovery(t *testing.T) {
	names := []string{"nina-" + uuid.New().String()[:8], "oscar-" + uuid.New().String()[:8]}
	tokens, workshops := make([]string, 2), make([]string, 2)
	var parcel string
	for i, name := range names {
		tokens[i], _ = setUp(t, name)
		eventually(t, "starter funds", func() bool { return account(t, tokens[i])["balance"] == 1000.0 })
		parcel = buyBusinessParcel(t, tokens[i], 2)
		workshops[i] = installWorkshop(t, tokens[i], parcel)
	}
	miller, baker := tokens[0], tokens[1]
	shopID := installShop(t, baker, parcel)
	receive(t, names[0], miller, "wheat", 18)
	receive(t, names[1], baker, "potato", 3)
	receive(t, names[1], baker, "carrot", 3)
	receive(t, names[1], baker, "bread", 500)
	run := func(args ...string) {
		t.Helper()
		if _, err := compose(args...); err != nil {
			t.Fatal(err)
		}
	}

	// saleIs は、終わっていない販売が、すべて指定した状態の1件以上になったかを返す。
	saleIs := func(status string) bool {
		t.Helper()
		got, err := psql("shop", "SELECT coalesce(string_agg(DISTINCT status, ','), '') FROM sales WHERE status NOT IN ('completed', 'cancelled')")
		if err != nil {
			t.Fatal(err)
		}
		return got == status
	}
	const bread = 500.0
	shown := placeDisplay(t, baker, shopID, 1, "bread", 40, bread)
	eventually(t, "display open", func() bool { return display(t, baker, shown)["status"] == "open" })

	// Inventoryの停止中: 製造の完成品の入庫、別の製造の材料の出庫、代金を確保した販売の出庫を待つ
	flour := startRun(t, miller, workshops[0], "flour", 3) // ゲーム内の3日
	eventually(t, "flour started", func() bool { return status(t, miller, production+"/v1/runs/"+flour) == "in_progress" })
	run("kill", "inventory")
	soup := startRun(t, baker, workshops[1], "vegetable_soup", 1)
	eventually(t, "flour waiting for storage", func() bool { return status(t, miller, production+"/v1/runs/"+flour) == "storing" })
	eventually(t, "sale waiting for goods", func() bool { return saleIs("issuing") })
	// Walletの停止中: 次の販売が、住民の代金の確保を待つ。
	// 次の日の発行を待つ間に止めると、住民は買い物をしないため、販売が待つまで止め直す
	waiting := false
	for attempt := 1; !waiting; attempt++ {
		if attempt > 10 {
			t.Fatal("no sale waits for the residents' funds")
		}
		run("kill", "wallet")
		for deadline := time.Now().Add(3 * time.Second); !waiting && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			waiting = saleIs("holding,issuing")
		}
		if !waiting {
			t.Logf("attempt %d: the wallet stopped before the allowance", attempt)
			run("up", "--detach", "--wait", "--no-build", "--no-deps", "wallet")
		}
	}

	// 依頼がOutboxからPub/Subへ送られるのを待ってから落とす。Emulatorは保存しないため、依頼は失われる
	time.Sleep(2 * time.Second)
	if got := status(t, baker, production+"/v1/runs/"+soup); got != "awaiting_materials" {
		t.Fatalf("soup before the crash = %v", got)
	}
	before := display(t, baker, shown)["remaining"].(float64)
	run("kill", "production", "shop", "population", "pubsub")
	run("up", "--detach", "--wait", "--no-build")

	within(t, recovery, "flour completed", func() bool { return status(t, miller, production+"/v1/runs/"+flour) == "completed" })
	within(t, recovery, "soup completed", func() bool { return status(t, baker, production+"/v1/runs/"+soup) == "completed" })
	within(t, recovery, "residents shop again", func() bool { return display(t, baker, shown)["remaining"].(float64) < before })
	expect(t, 202, baker, "POST", shop+"/v1/displays/"+shown+"/withdrawal", nil)
	within(t, recovery, "display withdrawn", func() bool { return display(t, baker, shown)["status"] == "withdrawn" })
	remaining := display(t, baker, shown)["remaining"].(float64)
	revenue := (bread - remaining) * 40
	tax := salesTax(t, names[1])
	within(t, recovery, "proceeds received", func() bool { return account(t, baker)["balance"] == 100+revenue-tax })

	// 再送が二重に処理される場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if a, b := account(t, miller), account(t, baker); a["balance"] != 300.0 || b["balance"] != 100+revenue-tax || a["held"] != 0.0 || b["held"] != 0.0 {
		t.Fatalf("after recovery: miller %v, baker %v", a, b)
	}
	if got := stocks(t, miller); got["wheat"] != 0 || got["flour"] != 9 {
		t.Errorf("miller after recovery: %v", got)
	}
	if got := stocks(t, baker); got["potato"] != 0 || got["carrot"] != 0 || got["vegetable_soup"] != 2 || got["bread"] != remaining {
		t.Errorf("baker after recovery: %v", got)
	}
}
