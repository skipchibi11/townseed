//go:build e2e

package e2e

import (
	"encoding/json"
	"testing"
	"time"
	"uuid"
)

// 運営が住民の口座へ発行し、住民がプレイヤーへ支払う。
// 依頼するサービスができるまでは、依頼をPub/Subへ直接送る。
func TestResidentsAccount(t *testing.T) {
	t.Parallel()
	name := "vera-" + uuid.New().String()[:8]
	token, _ := setUp(t, name)
	eventually(t, "starter funds", func() bool { return account(t, token)["balance"] == 1000.0 })
	command := func(eventType, id string, data object) {
		t.Helper()
		event, _ := json.Marshal(object{
			"eventId": uuid.New().String(), "eventType": eventType, "occurredAt": time.Now().UTC(),
			"aggregateId": id, "correlationId": uuid.New().String(), "data": data,
		})
		for range 3 {
			publish(t, "wallet-commands", id, event)
		}
	}
	residents := func(want string) func() bool {
		return func() bool {
			got, err := psql("wallet", "SELECT balance || ' ' || held FROM accounts WHERE kind = 'residents'")
			if err != nil {
				t.Fatal(err)
			}
			return got == want
		}
	}
	for range 2 { // 2日分のうち、上限の1,000シードまでを発行する
		id := uuid.New().String()
		command("wallet.allowance_requested.v1", id, object{"allowanceId": id, "amount": 600, "limit": 1000})
	}
	eventually(t, "allowance issued up to the limit", residents("1000 0"))

	hold := uuid.New().String()
	command("wallet.hold_requested.v1", hold, object{"holdId": hold, "payer": object{"kind": "residents"},
		"payee": object{"kind": "player", "playerId": "dev-" + name}, "amount": 80, "purpose": "shop_sale"})
	eventually(t, "residents' funds held", residents("1000 80"))
	command("wallet.settlement_requested.v1", hold, object{"holdId": hold})
	eventually(t, "sale paid by residents", func() bool { return account(t, token)["balance"] == 1080.0 })
	// 二重に処理される場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if !residents("920 0")() || account(t, token)["balance"] != 1080.0 {
		t.Fatal("a command was processed more than once")
	}
}
