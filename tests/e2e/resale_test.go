//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"
	"uuid"
)

// checkLand は、売買がすべて終わり、代金が台帳に1件ずつ対応し、各サービスの区画の複製がLandに一致することを確かめる。
func checkLand() error {
	same := func(what, database, query, otherDatabase, otherQuery string) error {
		var got, want string
		for range 50 { // 最後の通知が届くのを待つ
			var err error
			if want, err = psql(database, query); err != nil {
				return err
			}
			if got, err = psql(otherDatabase, otherQuery); err != nil {
				return err
			}
			if got == want {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return fmt.Errorf("%s:\n%s\n--- want ---\n%s", what, got, want)
	}
	if err := same("終わっていない売買", "land", "SELECT 0", "land", "SELECT count(*) FROM parcel_purchases WHERE status NOT IN ('completed', 'cancelled')"); err != nil {
		return err
	}
	if err := same("売買と台帳", "land", "SELECT id, price FROM parcel_purchases WHERE status = 'completed' ORDER BY id",
		"wallet", "SELECT coalesce(hold_id, payout_id), amount FROM ledger_entries WHERE reason IN ('parcel_purchase', 'parcel_sale', 'parcel_buyback') ORDER BY 1"); err != nil {
		return err
	}
	owners := "SELECT id, owner_id, version FROM parcels WHERE version > 0 ORDER BY id"
	for database, owner := range map[string]string{"farm": "cultivator_id", "production": "owner_id", "shop": "owner_id", "building": "owner_id"} {
		// 止めたままの区画（transfer_id）があってはならない
		if err := same(database+"の区画の複製", "land", owners,
			database, "SELECT id, nullif("+owner+", ''), version FROM parcels WHERE transfer_id IS NULL ORDER BY id"); err != nil {
			return err
		}
	}
	return same("人口の上限に数える区画", "land", "SELECT id FROM parcels WHERE owner_id IS NOT NULL ORDER BY id",
		"population", "SELECT id FROM parcels WHERE owned ORDER BY id")
}

func parcelOf(t *testing.T, token, id string) object {
	t.Helper()
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p := p.(object); p["id"] == id {
			return p
		}
	}
	t.Fatalf("parcel %s is missing", id)
	return nil
}

func buyOffered(t *testing.T, token, parcel string, price int) (purchase string) {
	t.Helper()
	return expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"price": price}, "Idempotency-Key", uuid.New().String())["id"].(string)
}

func sellToOperator(t *testing.T, token, parcel string) (purchase string) {
	t.Helper()
	return expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/buybacks", nil, "Idempotency-Key", uuid.New().String())["id"].(string)
}

func finished(t *testing.T, token, purchase, want string) {
	t.Helper()
	within(t, recovery, "purchase "+want, func() bool { return status(t, token, land+"/v1/purchases/"+purchase) == want })
}

// 使用中の商工業地は売れず、使い終えると、加工場と店舗ごと買い手に渡る。運営が買い取ると設備がなくなる。
// 売り出した区画を、販売中の区画を選ぶほかのテストが買わないよう、t.Parallelを付けない。
func TestResale(t *testing.T) {
	name := "olga-" + uuid.New().String()[:8]
	seller, _ := setUp(t, name)
	buyer, _ := setUp(t, "pete-"+uuid.New().String()[:8])
	for _, token := range []string{seller, buyer} {
		eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	}
	parcel := buyBusinessParcel(t, seller, 4)
	workshop := installWorkshop(t, seller, parcel)
	installShop(t, seller, parcel)
	receive(t, name, seller, "wheat", 60)
	run := startRun(t, seller, workshop, "flour", 10)
	expect(t, 200, seller, "PUT", land+"/v1/parcels/"+parcel+"/asking-price", object{"price": 300})
	if p := parcelOf(t, buyer, parcel); p["price"] != 300.0 || p["ownership"] != "other" || p["resale"] != nil {
		t.Fatalf("offered parcel = %v", p)
	}

	busy := buyOffered(t, buyer, parcel, 300)
	finished(t, buyer, busy, "cancelled")
	if p := expect(t, 200, buyer, "GET", land+"/v1/purchases/"+busy, nil); p["cancelReason"] != "in_use" {
		t.Fatalf("purchase = %v", p)
	}
	eventually(t, "run completed", func() bool { return status(t, seller, production+"/v1/runs/"+run) == "completed" })
	finished(t, buyer, buyOffered(t, buyer, parcel, 300), "completed")
	eventually(t, "facilities handed over", func() bool {
		workshops := expect(t, 200, buyer, "GET", production+"/v1/workshops", nil)["workshops"].([]any)
		shops := expect(t, 200, buyer, "GET", shop+"/v1/shops", nil)["shops"].([]any)
		return len(workshops) == 1 && workshops[0].(object)["id"] == workshop && len(shops) == 1
	})
	expect(t, 403, seller, "POST", production+"/v1/workshops/"+workshop+"/runs", object{"recipe": "flour", "batches": 1}, "Idempotency-Key", uuid.New().String())
	if a, b := account(t, seller), account(t, buyer); a["balance"] != 400.0 || b["balance"] != 700.0 || b["held"] != 0.0 {
		t.Fatalf("after the sale: seller %v, buyer %v", a, b)
	}

	eventually(t, "facilities on the map", func() bool {
		return scenery(t, seller, "workshops", parcel) != nil && scenery(t, seller, "shops", parcel) != nil
	})
	finished(t, buyer, sellToOperator(t, buyer, parcel), "completed")
	eventually(t, "facilities removed", func() bool {
		return scenery(t, seller, "workshops", parcel) == nil && scenery(t, seller, "shops", parcel) == nil
	})
	if p := parcelOf(t, seller, parcel); p["ownership"] != "none" || p["price"] != 500.0 || p["use"] != nil {
		t.Fatalf("parcel after the buyback = %v", p)
	}
	if balance := account(t, buyer)["balance"]; balance != 950.0 {
		t.Fatalf("balance after the buyback = %v", balance)
	}
}

// 売買の途中でサービスが落ち、配信中の通知が失われても、復旧後に最後まで1回だけ進む。
func TestResaleRecovery(t *testing.T) {
	seller, _ := setUp(t, "quinn-"+uuid.New().String()[:8])
	buyer, _ := setUp(t, "ruth-"+uuid.New().String()[:8])
	for _, token := range []string{seller, buyer} {
		eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	}
	buyFarmland := func(token string) (parcel string) {
		t.Helper()
		parcel = lastParcelForSale(t, token)
		finished(t, token, expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "farmland"},
			"Idempotency-Key", uuid.New().String())["id"].(string), "completed")
		return parcel
	}
	offered, returned := buyFarmland(seller), buyFarmland(buyer)
	eventually(t, "field", func() bool {
		code, _ := request(t, seller, "POST", farm+"/v1/fields", object{"parcelId": offered})
		return code == 201
	})
	expect(t, 200, seller, "PUT", land+"/v1/parcels/"+offered+"/asking-price", object{"price": 300})
	run := func(args ...string) {
		t.Helper()
		if _, err := compose(args...); err != nil {
			t.Fatal(err)
		}
	}

	// Walletの停止中: 運営の買い取りは、所有者がいなくなった後の支払いを待つ
	run("kill", "wallet")
	buyback := sellToOperator(t, buyer, returned)
	eventually(t, "buyback paying", func() bool { return status(t, buyer, land+"/v1/purchases/"+buyback) == "paying" })
	// 所有者の変更は再送されないため、Farmが受け取ってから止める
	eventually(t, "farm learned of the buyback", func() bool {
		held, err := psql("farm", "SELECT count(*) FROM parcels WHERE id = '"+returned+"' AND (cultivator_id <> '' OR transfer_id IS NOT NULL)")
		if err != nil {
			t.Fatal(err)
		}
		return held == "0"
	})
	// Farmの停止中: 使用中でないことの答えを待つ
	run("kill", "farm")
	purchase := buyOffered(t, buyer, offered, 300)
	time.Sleep(2 * time.Second) // 依頼がOutboxからPub/Subへ送られるのを待ってから落とし、依頼を失わせる
	if got := status(t, buyer, land+"/v1/purchases/"+purchase); got != "preparing" {
		t.Fatalf("purchase before the crash = %v", got)
	}
	run("kill", "land", "pubsub")
	run("up", "--detach", "--wait", "--no-build")

	finished(t, buyer, buyback, "completed")
	finished(t, buyer, purchase, "completed")
	eventually(t, "field handed over", func() bool {
		return len(expect(t, 200, buyer, "GET", farm+"/v1/fields", nil)["fields"].([]any)) == 2
	})
	time.Sleep(time.Second) // 再送が二重に処理される場合に備える
	if a, b := account(t, seller), account(t, buyer); a["balance"] != 800.0 || b["balance"] != 450.0 || b["held"] != 0.0 {
		t.Fatalf("after recovery: seller %v, buyer %v", a, b)
	}
}
