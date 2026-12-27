//go:build e2e

package e2e

import (
	"testing"
	"time"
	"uuid"
)

// 商工業地を買い、加工場を設置し、育てた小麦を小麦粉とパンにする。
// 製造中にProductionが止まって期限を過ぎても、復旧後に1回だけ在庫に入る。
func TestProduction(t *testing.T) {
	t.Parallel()
	token, field := setUp(t, "miller-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	key := func() string { return uuid.New().String() }

	// ほかのテストは先頭と末尾の区画を買うため、中ほどを選ぶ
	var forSale []string
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p := p.(object); p["price"] != nil {
			forSale = append(forSale, p["id"].(string))
		}
	}
	parcel := forSale[len(forSale)/2]
	expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "business"}, "Idempotency-Key", key())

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

	id := placeListing(t, token, "bread", 40, 3)
	eventually(t, "bread listed", func() bool { return listing(t, token, id)["status"] == "open" })
}
