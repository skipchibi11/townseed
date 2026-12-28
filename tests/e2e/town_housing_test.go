//go:build e2e

package e2e

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"
)

// checkHousing は、住宅の複製が一致し、家賃が人口の記録と台帳に1件ずつ対応することを確かめる。
func checkHousing() error {
	completed := "SELECT parcel_id FROM houses WHERE status = 'completed' ORDER BY 1"
	paid := "SELECT id, payee_id, amount FROM rent_payments WHERE status = 'paid' AND date <= {last} ORDER BY 1"
	for what, pair := range map[string][4]string{
		"終わっていない建築":    {"building", "SELECT 0", "building", "SELECT count(*) FROM houses WHERE status IN ('pending', 'building') OR (NOT paid AND status <> 'cancelled')"},
		"建築費と台帳":       {"building", "SELECT id, price FROM houses WHERE paid ORDER BY 1", "wallet", "SELECT hold_id, amount FROM ledger_entries WHERE reason = 'house_construction' ORDER BY 1"},
		"人口の上限に数える住宅":  {"building", completed, "population", "SELECT parcel_id FROM houses WHERE completed ORDER BY 1"},
		"地図の住宅":        {"building", completed, "town", "SELECT parcel_id FROM houses WHERE completed AND NOT removed ORDER BY 1"},
		"地価に数える住宅":     {"building", completed, "land", "SELECT parcel_id FROM facilities WHERE kind = 'house' AND NOT removed ORDER BY 1"},
		"終わっていない家賃":    {"building", "SELECT 0", "building", "SELECT count(*) FROM rent_payments WHERE status NOT IN ('paid', 'rejected') AND date <= {last}"},
		"家賃と、依頼した日の記録": {"population", "SELECT rent_id, date, population, rent_paid FROM days WHERE date <= {last} ORDER BY date", "building", "SELECT id, date, population, paid FROM rents WHERE date <= {last} ORDER BY date"},
		"家賃の合計と一致しない日": {"building", "SELECT 0", "building", `SELECT count(*) FROM rents r WHERE date <= {last} AND paid <>
			(SELECT coalesce(sum(amount), 0) FROM rent_payments WHERE rent_id = r.id AND status = 'paid')`},
		"多すぎる家賃": {"building", "SELECT 0", "building", "SELECT count(*) FROM rents r WHERE population / 15 < (SELECT count(*) FROM rent_payments WHERE rent_id = r.id)"},
		"家賃と台帳": {"building", paid, "wallet", `SELECT h.id, h.payee_player_id, e.amount FROM holds h JOIN ledger_entries e ON e.hold_id = h.id
			WHERE e.reason = 'house_rent' AND h.id = ANY('{{settled}}') ORDER BY 1`},
		"記録のない家賃": {"building", "SELECT 0", "wallet", "SELECT count(*) FROM holds WHERE purpose = 'house_rent' AND id <> ALL('{{all}}')"},
	} {
		var got, want string
		for range 50 { // 最後の通知が届くのを待つ
			// 直近の日は、まだ結果を待っていることがある。台帳を読んでから記録を読むと、先に書かれる記録は必ず見つかる
			last, err := psql("population", "SELECT max(date) - 5 FROM days")
			if err != nil {
				return err
			}
			settled, err := psql("building", "SELECT coalesce(string_agg(id::text, ','), '') FROM rent_payments WHERE status = 'paid' AND date <= "+last)
			if err != nil {
				return err
			}
			read := func(database, query string) (string, error) {
				all := ""
				if what == "記録のない家賃" && database == "wallet" {
					if all, err = psql("building", "SELECT coalesce(string_agg(id::text, ','), '') FROM rent_payments"); err != nil {
						return "", err
					}
				}
				return psql(database, strings.NewReplacer("{last}", last, "{settled}", settled, "{all}", all).Replace(query))
			}
			if want, err = read(pair[0], pair[1]); err != nil {
				return err
			}
			if got, err = read(pair[2], pair[3]); err != nil {
				return err
			}
			if got == want {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if got != want {
			return fmt.Errorf("%s:\n%s\n--- want ---\n%s", what, got, want)
		}
	}
	return nil
}

// 住宅地を買って家を建てると、人口の上限と周りの地価が上がり、住民が住む家の所有者だけが家賃を受け取る。
// 建築中は売れない。建築中にBuildingが落ちても、復旧後に完成する。売った家の家賃は買い手が受け取り、運営に売ると撤去される。
// 人口の上限と住民の残高を変えるため、TestPopulationより後に、t.Parallelを付けずに実行する。
func TestHousing(t *testing.T) {
	var tokens [3]string
	for i, name := range []string{"sara", "tom", "uma"} {
		tokens[i], _ = setUp(t, name+"-"+uuid.New().String()[:8])
		eventually(t, "starter funds", func() bool { return account(t, tokens[i])["balance"] == 1000.0 })
	}
	buyer := tokens[2]
	limit := func() float64 {
		_, body := request(t, buyer, "GET", population+"/v1/population", nil)
		limit, _ := body["limit"].(float64)
		return limit
	}
	houseOf := func(token string) object {
		_, body := request(t, token, "GET", building+"/v1/houses", nil)
		houses, _ := body["houses"].([]any)
		if len(houses) == 0 {
			return nil
		}
		return houses[0].(object)
	}
	build := func(token string, divisor int) (parcel string) {
		t.Helper()
		parcel = parcelForSale(t, token, divisor)
		before := limit()
		finished(t, token, expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "residential"},
			"Idempotency-Key", uuid.New().String())["id"].(string), "completed")
		eventually(t, "construction accepted", func() bool {
			code, _ := request(t, token, "POST", building+"/v1/houses", object{"parcelId": parcel}, "Idempotency-Key", uuid.New().String())
			return code == 202
		})
		eventually(t, "construction started", func() bool { return houseOf(token)["status"] == "building" })
		eventually(t, "limit includes the parcel", func() bool { return limit() >= before+5 })
		return parcel
	}
	expect(t, 401, "", "GET", building+"/v1/houses", nil)
	before := limit()

	first := build(tokens[0], 3)
	expect(t, 200, tokens[0], "PUT", land+"/v1/parcels/"+first+"/asking-price", object{"price": 100})
	early := buyOffered(t, buyer, first, 100)
	finished(t, buyer, early, "cancelled")
	if p := expect(t, 200, buyer, "GET", land+"/v1/purchases/"+early, nil); p["cancelReason"] != "in_use" {
		t.Fatalf("purchase during the construction = %v", p)
	}
	visible := func(parcel string) func() bool {
		return func() bool { return scenery(t, buyer, "houses", parcel)["completed"] == true }
	}
	eventually(t, "house on the map", visible(first))
	eventually(t, "limit includes the house", func() bool { return limit() == before+20 })

	second := build(tokens[1], 4)
	if _, err := compose("kill", "building", "pubsub"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second) // 建築の3日より長く止める
	if _, err := compose("up", "--detach", "--wait", "--no-build"); err != nil {
		t.Fatal(err)
	}
	within(t, recovery, "house completed after the restart", visible(second))
	within(t, recovery, "limit includes both houses", func() bool { return limit() == before+40 })
	parcels := map[string]string{tokens[0]: first, tokens[1]: second}
	for token, parcel := range parcels {
		want := map[string]bool{"completed": true, "parcelId": true}
		for key := range scenery(t, buyer, "houses", parcel) {
			if !want[key] {
				t.Errorf("the scenery shows %s", key)
			}
		}
		if h := houseOf(token); h["status"] != "completed" {
			t.Fatalf("house = %v", h)
		}
	}
	if err := checkPrices(); err != nil {
		t.Fatal(err)
	}

	// 1日が1秒で進む環境では、前のテストの買い物や停止で、人口の日付が遅れている。家賃は完成した日の次の日から始まる
	within(t, 3*time.Minute, "population reaches the completion", func() bool {
		date, err := psql("population", "SELECT max(date) FROM days")
		if err != nil {
			t.Fatal(err)
		}
		due, err := psql("building", "SELECT max(completes_at) / 86400 + 1 FROM houses WHERE status = 'completed'")
		if err != nil {
			t.Fatal(err)
		}
		today, _ := strconv.Atoi(date)
		first, _ := strconv.Atoi(due)
		return first > 0 && today > first
	})
	// 住民は20人なので、住むのは1軒だけ
	residents := expect(t, 200, buyer, "GET", population+"/v1/population", nil)["population"]
	if residents != 20.0 {
		t.Fatalf("population = %v", residents)
	}
	within(t, recovery, "one house is occupied", func() bool {
		return (houseOf(tokens[0])["occupied"] == true) != (houseOf(tokens[1])["occupied"] == true)
	})
	home, empty := tokens[0], tokens[1]
	if houseOf(empty)["occupied"] == true {
		home, empty = empty, home
	}
	balance := func(token string) float64 { return account(t, token)["balance"].(float64) }
	start, vacant := balance(home), balance(empty)
	within(t, recovery, "rent received", func() bool { return balance(home) >= start+60 })
	if got := balance(empty); got != vacant {
		t.Fatalf("the empty house earned %v", got-vacant)
	}

	expect(t, 200, home, "PUT", land+"/v1/parcels/"+parcels[home]+"/asking-price", object{"price": 100})
	finished(t, buyer, buyOffered(t, buyer, parcels[home], 100), "completed")
	eventually(t, "house handed over", func() bool { return houseOf(buyer)["occupied"] == true && houseOf(home) == nil })
	within(t, recovery, "rent goes to the buyer", func() bool { return balance(buyer) >= 960 })
	// 売買の前に決まった家賃が届くのを待つ
	time.Sleep(3 * time.Second)
	sold := balance(home)
	time.Sleep(3 * time.Second)
	if got := balance(home); got != sold {
		t.Fatalf("the seller earned %v after the sale", got-sold)
	}

	for token, parcel := range map[string]string{buyer: parcels[home], empty: parcels[empty]} {
		finished(t, token, sellToOperator(t, token, parcel), "completed")
		eventually(t, "house removed", func() bool { return scenery(t, buyer, "houses", parcel) == nil && houseOf(token) == nil })
	}
	eventually(t, "limit without the houses", func() bool { return limit() == before })
	eventually(t, "no rent without houses", func() bool {
		got, err := psql("building", "SELECT paid FROM rents WHERE paid IS NOT NULL ORDER BY date DESC LIMIT 1")
		if err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(got)
		return err == nil && n == 0
	})
}
