//go:build e2e

package e2e

import (
	"encoding/json"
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
// 住民がプレイヤーへ支払った分は、次の日の発行で補われる。
// 止まっていた間に過ぎた日も、復旧後に1回ずつ処理される。
// 口座の残高を確かめるため、Walletを止めるテストと重ならないよう、t.Parallelを付けない。
func TestPopulation(t *testing.T) {
	name := "vera-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	expect(t, 401, "", "GET", population+"/v1/population", nil)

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

	if _, err := compose("kill", "population"); err != nil {
		t.Fatal(err)
	}
	// 買い物を依頼するサービスができるまでは、依頼をPub/Subへ直接送る
	hold := uuid.New().String()
	command := func(eventType string, data object) {
		t.Helper()
		data["holdId"] = hold
		event, _ := json.Marshal(object{
			"eventId": uuid.New().String(), "eventType": eventType, "occurredAt": time.Now().UTC(),
			"aggregateId": hold, "correlationId": uuid.New().String(), "data": data,
		})
		for range 3 {
			publish(t, "wallet-commands", hold, event)
		}
	}
	command("wallet.hold_requested.v1", object{"payer": object{"kind": "residents"},
		"payee": object{"kind": "player", "playerId": "dev-" + name}, "amount": 1500, "purpose": "shop_sale"})
	eventually(t, "residents' funds held", func() bool { return residentsAccount(t) == "4200 1500" })
	command("wallet.settlement_requested.v1", object{})
	eventually(t, "sale paid by residents", func() bool { return account(t, token)["balance"] == 2500.0 })
	time.Sleep(3 * time.Second) // ゲーム内の3日。二重に支払われる場合に、届くはずの時間も兼ねる
	if got := residentsAccount(t); got != "2700 0" {
		t.Fatalf("residents during the downtime = %s", got)
	}
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "population"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "allowance after the restart", func() bool { return residentsAccount(t) == "4200 0" })
	if got := account(t, token)["balance"]; got != 2500.0 {
		t.Fatalf("balance = %v, want 2500", got)
	}
}
