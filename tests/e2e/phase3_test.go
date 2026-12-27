//go:build e2e

package e2e

import (
	"encoding/json"
	"testing"
	"time"
	"uuid"
)

// buyBusinessParcel は、販売中の区画をほぼ等分した位置から1つを商工業地として買う。
// 同時に進むほかのテストは先頭と末尾の区画を買うため、テストごとに違う位置を選ぶ。
func buyBusinessParcel(t *testing.T, token string, divisor int) string {
	t.Helper()
	var forSale []string
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p := p.(object); p["price"] != nil {
			forSale = append(forSale, p["id"].(string))
		}
	}
	parcel := forSale[len(forSale)/divisor]
	expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "business"}, "Idempotency-Key", uuid.New().String())
	return parcel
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
	key := func() string { return uuid.New().String() }

	parcel := buyBusinessParcel(t, token, 2)

	current := func() object {
		t.Helper()
		workshops := expect(t, 200, token, "GET", production+"/v1/workshops", nil)["workshops"].([]any)
		if len(workshops) == 0 {
			return nil
		}
		return workshops[0].(object)
	}
	var workshop string
	eventually(t, "installation accepted", func() bool {
		code, body := request(t, token, "POST", production+"/v1/workshops", object{"parcelId": parcel}, "Idempotency-Key", key())
		workshop, _ = body["id"].(string)
		return code == 202
	})
	eventually(t, "workshop ready", func() bool { return current()["status"] == "ready" })
	eventually(t, "payments settled", func() bool {
		a := account(t, token)
		return a["balance"] == 300.0 && a["held"] == 0.0
	})

	start := func(recipe string, batches int) string {
		t.Helper()
		return expect(t, 202, token, "POST", production+"/v1/workshops/"+workshop+"/runs", object{"recipe": recipe, "batches": batches},
			"Idempotency-Key", key())["id"].(string)
	}
	run := func(id string) any { return status(t, token, production+"/v1/runs/"+id) }

	missing := start("flour", 1)
	eventually(t, "run without wheat rejected", func() bool { return run(missing) == "rejected" })

	expect(t, 202, token, "POST", farm+"/v1/fields/"+field+"/plantings", object{"crop": "wheat"}, "Idempotency-Key", key())
	eventually(t, "wheat harvested", func() bool {
		id, _ := planting(t, token)["id"].(string)
		code, _ := request(t, token, "POST", farm+"/v1/plantings/"+id+"/harvest", nil)
		return code == 200
	})
	eventually(t, "wheat in stock", func() bool { return stocks(t, token)["wheat"] == 9 })

	flour := start("flour", 1)
	eventually(t, "flour finished", func() bool { return run(flour) == "completed" })
	if got := stocks(t, token); got["wheat"] != 3 || got["flour"] != 3 {
		t.Fatalf("stocks = %v", got)
	}

	bread := start("bread", 1)
	eventually(t, "bread started", func() bool { return run(bread) != "awaiting_materials" })
	if _, err := compose("kill", "production"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second) // ゲーム内の2日。製造は1日で終わる
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "production"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "bread finished after the restart", func() bool {
		code, body := request(t, token, "GET", production+"/v1/runs/"+bread, nil)
		return code == 200 && body["status"] == "completed"
	})
	if got := stocks(t, token); got["flour"] != 0 || got["bread"] != 3 {
		t.Fatalf("stocks = %v", got)
	}

	id := placeListing(t, token, "bread", 40, 1)
	eventually(t, "bread listed", func() bool { return listing(t, token, id)["status"] == "open" })

	sold := placeDisplay(t, token, installShop(t, token, parcel), 1, "bread", 40, 2)
	eventually(t, "bread sold to visitors", func() bool { return display(t, token, sold)["status"] == "sold_out" })
	eventually(t, "proceeds received", func() bool { return account(t, token)["balance"] == 180.0 })
	if n := stocks(t, token)["bread"]; n != 1 {
		t.Fatalf("bread = %v, want 1", n)
	}
}

// 販売中にShopが止まって日付が変わっても、復旧後に過ぎた分が1回だけ売れる。
// 売れた数と代金は、在庫、残高、台帳に一致する。
func TestShop(t *testing.T) {
	t.Parallel()
	name := "baker-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	other := login(t, "thief-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	id := installShop(t, token, buyBusinessParcel(t, token, 3))

	// 製造を待たずに、多くのパンを在庫に入れる
	receipt := uuid.New().String()
	event, _ := json.Marshal(object{
		"eventId": uuid.New().String(), "eventType": "inventory.receipt_requested.v1", "occurredAt": time.Now().UTC(),
		"aggregateId": receipt, "correlationId": uuid.New().String(),
		"data": object{"receiptId": receipt, "ownerId": "dev-" + name, "item": "bread", "quantity": 1030},
	})
	publish(t, "inventory-commands", receipt, event)
	eventually(t, "bread in stock", func() bool { return stocks(t, token)["bread"] == 1030 })

	expect(t, 403, other, "POST", shop+"/v1/shops/"+id+"/displays", object{"shelf": 1, "item": "bread", "unitPrice": 1, "quantity": 1}, "Idempotency-Key", uuid.New().String())
	small, large := placeDisplay(t, token, id, 1, "bread", 40, 30), placeDisplay(t, token, id, 2, "bread", 10, 1000)
	eventually(t, "displays open", func() bool {
		return display(t, token, small)["status"] == "open" && display(t, token, large)["status"] == "open"
	})
	if _, err := compose("kill", "shop"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second) // ゲーム内の3日
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "shop"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "small display sold out", func() bool { return display(t, token, small)["status"] == "sold_out" })
	if d := display(t, token, large); d["remaining"].(float64) > 970 { // 同じ日数が過ぎ、同じ数以上が売れている
		t.Fatalf("large display = %v", d)
	}
	expect(t, 403, other, "POST", shop+"/v1/displays/"+large+"/withdrawal", nil)
	expect(t, 202, token, "POST", shop+"/v1/displays/"+large+"/withdrawal", nil)
	eventually(t, "large display withdrawn", func() bool { return display(t, token, large)["status"] == "withdrawn" })

	remaining := display(t, token, large)["remaining"].(float64)
	revenue := 30*40 + (1000-remaining)*10
	eventually(t, "proceeds match the sales", func() bool { return account(t, token)["balance"] == 300+revenue })
	// 二重に売れる場合に備え、次の日が過ぎるのを待ってから確認する
	time.Sleep(2 * time.Second)
	if a, n := account(t, token), stocks(t, token)["bread"]; a["balance"] != 300+revenue || n != remaining {
		t.Fatalf("account = %v, bread = %v; want balance %v, bread %v", a, n, 300+revenue, remaining)
	}
	var recorded float64
	for _, transaction := range expect(t, 200, token, "GET", wallet+"/v1/account/transactions", nil)["transactions"].([]any) {
		if transaction := transaction.(object); transaction["reason"] == "shop_sale" {
			recorded += transaction["amount"].(float64)
		}
	}
	if recorded != revenue {
		t.Fatalf("ledger shows %v, want %v", recorded, revenue)
	}
}
