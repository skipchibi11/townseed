//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"
	"uuid"
)

func residentsAccount(t *testing.T) string {
	t.Helper()
	got, err := psql("wallet", "SELECT balance || ' ' || held FROM accounts WHERE kind = 'residents'")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// holdResidentsFunds は、住民の残高を確保して使えなくし、戻す関数を返す。
func holdResidentsFunds(t *testing.T, amount int) (release func()) {
	t.Helper()
	hold := uuid.New().String()
	command := func(eventType string, data object) {
		t.Helper()
		data["holdId"] = hold
		event, _ := json.Marshal(object{
			"eventId": uuid.New().String(), "eventType": eventType, "occurredAt": time.Now().UTC(),
			"aggregateId": hold, "correlationId": uuid.New().String(), "data": data,
		})
		publish(t, "wallet-commands", hold, event)
	}
	command("wallet.hold_requested.v1", object{
		"payer": object{"kind": "residents"}, "payee": object{"kind": "operator"}, "amount": amount, "purpose": "test_hold",
	})
	return func() {
		t.Helper()
		command("wallet.release_requested.v1", object{})
	}
}

// salesTax は、プレイヤーの販売にかかる売上税の合計を返す。税は販売ごとに計算し、端数を切り捨てる。
func salesTax(t *testing.T, name string) float64 {
	t.Helper()
	got, err := psql("shop", "SELECT coalesce(sum(total / 10), 0) FROM sales WHERE player_id = 'dev-"+name+"' AND status <> 'cancelled'")
	if err != nil {
		t.Fatal(err)
	}
	tax, err := strconv.ParseFloat(got, 64)
	if err != nil {
		t.Fatal(err)
	}
	return tax
}

// Populationが日ごとに発行を依頼し、住民の口座は7日分（20人×30シード×7日）まで貯まる。
// 需要の60%が買えると人口が増え、買えなくなると減る。代金は住民の口座から店主へ移る。
// 住民が使える残高がなければ、棚に商品があっても1つも売れず、人口も増えない。
// 人口が50人になると景観は石畳に変わり、減ると土の小道に戻る。
// 止まっていた間に過ぎた日も、復旧後に1日ずつ処理される。人口の通知が失われても、次の日の通知で景観が追いつく。
// 口座の残高を確かめ、全サービスを巻き込むため、t.Parallelを付けない。
func TestPopulation(t *testing.T) {
	name := "vera-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	expect(t, 401, "", "GET", population+"/v1/population", nil)
	people := func() (count, satisfaction float64) {
		body := expect(t, 200, token, "GET", population+"/v1/population", nil)
		satisfaction, _ = body["satisfaction"].(float64)
		return body["population"].(float64), satisfaction
	}

	stage := func() float64 {
		code, body := request(t, token, "GET", town+"/v1/scenery", nil)
		if code != 200 {
			return 0
		}
		return body["landscape"].(object)["stage"].(float64)
	}
	if got := stage(); got != 1 {
		t.Fatalf("landscape starts at stage %v", got)
	}
	// 人口の上限が50人を超えるよう、区画の持ち主を増やす
	for range 6 {
		setUp(t, "neighbor-"+uuid.New().String()[:8])
	}

	eventually(t, "limit follows the owned parcels", func() bool {
		owned := 0
		for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
			if p.(object)["ownership"] != "none" {
				owned++
			}
		}
		body := expect(t, 200, token, "GET", population+"/v1/population", nil)
		return owned > 0 && body["population"] == 20.0 && body["limit"] == float64(20+5*owned)
	})
	eventually(t, "allowance issued up to the limit", func() bool { return residentsAccount(t) == "4200 0" })

	id := installShop(t, token, buyBusinessParcel(t, token, 3))
	items := []string{"flour", "bread", "strawberry_jam"} // 5品目のうち3品目で、需要の60%になる
	displays := make([]string, len(items))
	release := holdResidentsFunds(t, 4200)
	eventually(t, "residents have no money to spend", func() bool { return residentsAccount(t) == "4200 4200" })
	for i, item := range items {
		receive(t, name, token, item, 500)
		displays[i] = placeDisplay(t, token, id, i+1, item, 10, 500)
	}
	// refused は、残高が足りずに取り消した販売と、代金を確保できた販売の数を返す。
	refused := func() (cancelled, sold int) {
		t.Helper()
		got, err := psql("shop", `SELECT count(*) FILTER (WHERE status = 'cancelled') || ' ' || count(*) FILTER (WHERE status NOT IN ('cancelled', 'holding'))
			FROM sales WHERE player_id = 'dev-`+name+`'`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Sscan(got, &cancelled, &sold); err != nil {
			t.Fatal(err)
		}
		return cancelled, sold
	}
	eventually(t, "sales refused for lack of money", func() bool { cancelled, _ := refused(); return cancelled >= 2*len(items) })
	if _, sold := refused(); sold != 0 {
		t.Fatalf("%d sales without money", sold)
	}
	if count, satisfaction := people(); count != 20 || satisfaction != 0 {
		t.Fatalf("population without money = %v, satisfaction %v", count, satisfaction)
	}
	release()
	eventually(t, "population grows", func() bool { count, satisfaction := people(); return count > 20 && satisfaction >= 60 })

	if _, err := compose("kill", "population", "town", "pubsub"); err != nil {
		t.Fatal(err)
	}
	last, err := psql("population", "SELECT population FROM days ORDER BY date DESC LIMIT 1")
	if err != nil {
		t.Fatal(err)
	}
	before, err := strconv.ParseFloat(last, 64)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second) // ゲーム内の3日
	if _, err := compose("up", "--detach", "--wait", "--no-build"); err != nil {
		t.Fatal(err)
	}
	within(t, recovery, "population grows after the restart", func() bool { count, _ := people(); return count > before })

	within(t, recovery, "landscape is paved", func() bool { count, _ := people(); return count >= 50 && stage() == 2 })

	for _, d := range displays {
		expect(t, 202, token, "POST", shop+"/v1/displays/"+d+"/withdrawal", nil)
	}
	sold := 0.0
	for i, d := range displays {
		within(t, recovery, "display withdrawn", func() bool { return display(t, token, d)["status"] == "withdrawn" })
		remaining := display(t, token, d)["remaining"].(float64)
		sold += 500 - remaining
		within(t, recovery, items[i]+" returned", func() bool { return stocks(t, token)[items[i]] == remaining })
	}
	within(t, recovery, "sales paid by residents", func() bool { return account(t, token)["balance"] == 300+sold*10-salesTax(t, name) })
	within(t, recovery, "population shrinks without goods", func() bool { count, satisfaction := people(); return count == 20 && satisfaction == 0 })
	within(t, recovery, "landscape returns to the dirt path", func() bool { return stage() == 1 })
	within(t, recovery, "allowance refills the account", func() bool {
		var balance, held int
		_, err := fmt.Sscan(residentsAccount(t), &balance, &held)
		return err == nil && balance >= 4200 && held == 0
	})
}
