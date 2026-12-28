//go:build e2e

package e2e

import (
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

// Populationが日ごとに発行を依頼し、住民の口座は7日分（20人×30シード×7日）まで貯まる。
// 需要の60%が買えると人口が増え、買えなくなると減る。代金は住民の口座から店主へ移る。
// 人口が50人になると景観は石畳に変わり、減ると土の小道に戻る。
// 止まっていた間に過ぎた日も、復旧後に1日ずつ処理される。
// 口座の残高を確かめるため、Walletを止めるテストと重ならないよう、t.Parallelを付けない。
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
	for i, item := range items {
		receive(t, name, token, item, 500)
		displays[i] = placeDisplay(t, token, id, i+1, item, 10, 500)
	}
	eventually(t, "population grows", func() bool { count, satisfaction := people(); return count > 20 && satisfaction >= 60 })

	if _, err := compose("kill", "population"); err != nil {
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
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "population"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "population grows after the restart", func() bool { count, _ := people(); return count > before })

	within(t, time.Minute, "landscape is paved", func() bool { count, _ := people(); return count >= 50 && stage() == 2 })

	for _, d := range displays {
		expect(t, 202, token, "POST", shop+"/v1/displays/"+d+"/withdrawal", nil)
	}
	sold := 0.0
	for i, d := range displays {
		eventually(t, "display withdrawn", func() bool { return display(t, token, d)["status"] == "withdrawn" })
		remaining := display(t, token, d)["remaining"].(float64)
		sold += 500 - remaining
		eventually(t, items[i]+" returned", func() bool { return stocks(t, token)[items[i]] == remaining })
	}
	eventually(t, "sales paid by residents", func() bool { return account(t, token)["balance"] == 300+sold*10 })
	within(t, time.Minute, "population shrinks without goods", func() bool { count, satisfaction := people(); return count == 20 && satisfaction == 0 })
	eventually(t, "landscape returns to the dirt path", func() bool { return stage() == 1 })
	eventually(t, "allowance refills the account", func() bool {
		var balance, held int
		_, err := fmt.Sscan(residentsAccount(t), &balance, &held)
		return err == nil && balance >= 4200 && held == 0
	})
}
