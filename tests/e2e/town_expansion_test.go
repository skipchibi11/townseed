//go:build e2e

package e2e

import (
	"fmt"
	"sync"
	"testing"
	"time"
	"uuid"
)

// 登録で区画が埋まる前に街が広がり、最初の定員の128人を超えて登録でき、全員が初期区画を受け取る。
// 人口の上限を大きく変えるため、TestPopulationより後に、t.Parallelを付けずに実行する。
func TestTownExpansion(t *testing.T) {
	const players = 130
	prefix := "settler-" + uuid.New().String()[:8]
	tokens := make([]string, players)
	parcels := func(token string) (all []any, mine int) {
		all = expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any)
		for _, p := range all {
			if p.(object)["ownership"] == "mine" {
				mine++
			}
		}
		return all, mine
	}

	join := func(from, to int) {
		t.Helper()
		var wg sync.WaitGroup
		slots := make(chan struct{}, 10)
		for i := from; i < to; i++ {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				name := fmt.Sprintf("%s-%d", prefix, i)
				_, body := request(t, "", "POST", idp+"/token", object{"name": name})
				tokens[i], _ = body["token"].(string)
				if code, body := request(t, tokens[i], "POST", player+"/v1/players", object{"displayName": fmt.Sprint("開拓者", i)}); code != 201 {
					t.Errorf("player %d = %d %v", i, code, body)
				}
			})
		}
		wg.Wait()
	}
	// ほかのテストの登録者の数は決まっていないため、広がるまで10人ずつ増やす。
	// 残りは20以上あるので、広がる前に満員になることはない
	joined := 0
	for ; joined < 110; joined += 10 {
		if all, _ := parcels(login(t, prefix)); len(all) > 256 {
			break
		}
		join(joined, joined+10)
		for _, token := range tokens[joined : joined+10] {
			eventually(t, "starter parcel", func() bool { _, mine := parcels(token); return mine == 1 })
		}
		time.Sleep(1500 * time.Millisecond) // 残りの確認は1秒ごと
	}
	eventually(t, "capacity raised", func() bool {
		capacity, err := psql("player", "SELECT max_players FROM town_capacity")
		if err != nil {
			t.Fatal(err)
		}
		return capacity != "128"
	})
	join(joined, players)
	for _, token := range tokens[joined:] {
		eventually(t, "starter parcel", func() bool { _, mine := parcels(token); return mine == 1 })
	}
}
