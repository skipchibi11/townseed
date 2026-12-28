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

func populationLimit(t *testing.T, token string) float64 {
	t.Helper()
	_, body := request(t, token, "GET", population+"/v1/population", nil)
	limit, _ := body["limit"].(float64)
	return limit
}

// houseOf は、プレイヤーの最初の住宅を返す。なければnilを返す。
func houseOf(t *testing.T, token string) object {
	t.Helper()
	_, body := request(t, token, "GET", building+"/v1/houses", nil)
	houses, _ := body["houses"].([]any)
	if len(houses) == 0 {
		return nil
	}
	return houses[0].(object)
}

func buyResidentialParcel(t *testing.T, token string, divisor int) (parcel string) {
	t.Helper()
	parcel = parcelForSale(t, token, divisor)
	finished(t, token, expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": "residential"},
		"Idempotency-Key", uuid.New().String())["id"].(string), "completed")
	return parcel
}

// requestHouse は、Buildingに区画の所有者が届くのを待って、建築を申し込む。
func requestHouse(t *testing.T, token, parcel string) {
	t.Helper()
	eventually(t, "construction accepted", func() bool {
		code, _ := request(t, token, "POST", building+"/v1/houses", object{"parcelId": parcel}, "Idempotency-Key", uuid.New().String())
		return code == 202
	})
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
	limit := func() float64 { return populationLimit(t, buyer) }
	houseOf := func(token string) object { return houseOf(t, token) }
	build := func(token string, divisor int) (parcel string) {
		t.Helper()
		before := limit()
		parcel = buyResidentialParcel(t, token, divisor)
		requestHouse(t, token, parcel)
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

// 家賃、建築費、住宅の売買の途中でサービスが落ち、配信中の依頼が失われても、復旧後に最後まで1回だけ進む。
// 止まっていた間に過ぎた日の家賃も1日ずつ払う。住民の残高が足りない日は払わず、後の日に繰り越さない。
// PopulationとTownの停止中に撤去した住宅は、復旧後に人口の上限と地図から消える。
// 住民の残高を確かめ、全サービスを巻き込むため、TestPopulationより後に、t.Parallelを付けずに実行する。
func TestHousingRecovery(t *testing.T) {
	var names, tokens [3]string
	for i, name := range []string{"wendy", "xavier", "yuki"} {
		names[i] = name + "-" + uuid.New().String()[:8]
		tokens[i], _ = setUp(t, names[i])
		eventually(t, "starter funds", func() bool { return account(t, tokens[i])["balance"] == 1000.0 })
	}
	seller, buyer, builder := tokens[0], tokens[1], tokens[2]
	run := func(args ...string) {
		t.Helper()
		if _, err := compose(args...); err != nil {
			t.Fatal(err)
		}
	}
	query := func(database, query string) string {
		t.Helper()
		got, err := psql(database, query)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// 途中で失敗しても、止めたサービスがほかのテストを巻き込まないようにする
	t.Cleanup(func() {
		if _, err := compose("up", "--detach", "--wait", "--no-build"); err != nil {
			t.Error(err)
		}
	})
	// stopBeforeRent は、住民がその日の発行を受け取り、家賃の結果を待つところでBuildingを止め、待っている家賃のIDと日付を返す。
	stopBeforeRent := func() (rent, date string) {
		t.Helper()
		run("kill", "population")
		time.Sleep(time.Second) // 送信済みの依頼が届くのを待つ
		eventually(t, "no rent in progress", func() bool {
			return query("building", "SELECT count(*) FROM rent_payments WHERE status IN ('pending', 'paying')") == "0"
		})
		run("kill", "building")
		run("up", "--detach", "--wait", "--no-build", "--no-deps", "population")
		within(t, recovery, "rent waiting for the building", func() bool {
			waiting := query("population", "SELECT rent_id, date FROM days WHERE rent_id IS NOT NULL AND rent_paid IS NULL")
			var found bool
			rent, date, found = strings.Cut(waiting, "|")
			// Buildingが受け取った後の家賃なら、答えが届いて次の日へ進む
			return found && query("building", "SELECT count(*) FROM rents WHERE id = '"+rent+"'") == "0"
		})
		return rent, date
	}
	// balanced は、残高が、家賃を除いた額と、払われた家賃の合計に一致するのを待つ。
	balanced := func(i int, base float64) {
		t.Helper()
		var got, want float64
		for range 50 {
			rent, err := strconv.ParseFloat(query("building", "SELECT coalesce(sum(amount), 0) FROM rent_payments WHERE status = 'paid' AND payee_id = 'dev-"+names[i]+"'"), 64)
			if err != nil {
				t.Fatal(err)
			}
			a := account(t, tokens[i])
			got, want = a["balance"].(float64), base+rent
			if got == want && a["held"] == 0.0 {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("balance of %s = %v, want %v", names[i], got, want)
	}

	before := populationLimit(t, buyer)
	home := buyResidentialParcel(t, seller, 3)
	site := buyResidentialParcel(t, builder, 4)
	requestHouse(t, seller, home)
	// 前のテストの停止で、人口の日付が遅れている。追いつくまで入居しない
	within(t, 5*time.Minute, "house occupied", func() bool { return houseOf(t, seller)["occupied"] == true })
	expect(t, 200, seller, "PUT", land+"/v1/parcels/"+home+"/asking-price", object{"price": 100})

	// Buildingの停止中: 家賃の依頼と、使用中でないことの答えを待つ
	rent, date := stopBeforeRent()
	purchase := buyOffered(t, buyer, home, 100)
	time.Sleep(2 * time.Second) // 依頼がOutboxからPub/Subへ送られるのを待つ
	if got := status(t, buyer, land+"/v1/purchases/"+purchase); got != "preparing" {
		t.Fatalf("purchase without the building = %v", got)
	}
	// Walletの停止中: 家賃、建築費、区画の代金の確保を待つ
	run("kill", "wallet")
	run("up", "--detach", "--wait", "--no-build", "--no-deps", "building")
	payments := "SELECT payee_id, status FROM rent_payments WHERE rent_id = '" + rent + "'"
	within(t, recovery, "rent waiting for the funds", func() bool { return query("building", payments) == "dev-"+names[0]+"|pending" })
	requestHouse(t, builder, site)
	within(t, recovery, "purchase waiting for the funds", func() bool { return status(t, buyer, land+"/v1/purchases/"+purchase) == "pending" })
	time.Sleep(2 * time.Second) // Emulatorは保存しないため、送った依頼は次の停止で失われる
	if got := houseOf(t, builder)["status"]; got != "pending" {
		t.Fatalf("house before the crash = %v", got)
	}
	run("kill", "building", "population", "land", "pubsub")
	run("up", "--detach", "--wait", "--no-build")

	within(t, recovery, "rent paid to the owner of the day", func() bool { return query("building", payments) == "dev-"+names[0]+"|paid" })
	finished(t, buyer, purchase, "completed")
	within(t, recovery, "house completed", func() bool { return houseOf(t, builder)["status"] == "completed" })
	eventually(t, "house handed over", func() bool { return houseOf(t, buyer)["status"] == "completed" && houseOf(t, seller) == nil })
	eventually(t, "limit includes both houses", func() bool { return populationLimit(t, buyer) == before+40 })
	within(t, recovery, "days go on", func() bool {
		return query("building", "SELECT count(*) >= 5 FROM rents WHERE paid IS NOT NULL AND date > "+date) == "t"
	})
	// 住民は20人なので、どの日も1軒だけに払う
	if got := query("building", `SELECT coalesce(string_agg(date::text, ','), '') FROM rents r
		WHERE date >= `+date+` AND (SELECT count(*) FROM rent_payments WHERE rent_id = r.id) <> 1`); got != "" {
		t.Fatalf("days without exactly one rent: %s", got)
	}
	balanced(0, 300) // 1000 - 500 - 300 + 100
	balanced(1, 900)
	balanced(2, 200)

	// 住民の残高がない間は、家賃を払わずに次の日へ進む
	_, date = stopBeforeRent()
	// 人口が多かったときの残高が、今の上限（20人×30シード×7日）を超えて残っていることがある。上限以上なら、次の日も発行されない
	var funds, held int
	eventually(t, "allowance fills the account", func() bool {
		_, err := fmt.Sscan(residentsAccount(t), &funds, &held)
		return err == nil && funds >= 4200 && held == 0
	})
	release := holdResidentsFunds(t, funds)
	eventually(t, "residents have no money to spend", func() bool { return residentsAccount(t) == fmt.Sprint(funds, " ", funds) })
	run("up", "--detach", "--wait", "--no-build", "--no-deps", "building")
	since := " FROM rent_payments WHERE date >= " + date
	within(t, recovery, "rents rejected", func() bool { return query("building", "SELECT count(*) >= 3"+since+" AND status = 'rejected'") == "t" })
	if got := query("building", "SELECT count(*)"+since+" AND status IN ('paying', 'paid')"); got != "0" {
		t.Fatalf("%s rents were paid without money", got)
	}
	release()
	within(t, recovery, "rents paid again", func() bool { return query("building", "SELECT count(*) >= 2"+since+" AND status = 'paid'") == "t" })
	balanced(1, 900)
	balanced(2, 200)

	// PopulationとTownの停止中に、運営が住宅を撤去する
	run("kill", "population", "town")
	finished(t, buyer, sellToOperator(t, buyer, home), "completed")
	finished(t, builder, sellToOperator(t, builder, site), "completed")
	eventually(t, "houses removed", func() bool { return houseOf(t, buyer) == nil && houseOf(t, builder) == nil })
	run("up", "--detach", "--wait", "--no-build", "--no-deps", "population", "town")
	for _, database := range []string{"population", "town"} {
		within(t, recovery, "removal reaches "+database, func() bool {
			return query(database, "SELECT count(*) FROM houses WHERE completed AND parcel_id IN ('"+home+"', '"+site+"')"+
				map[string]string{"town": " AND NOT removed"}[database]) == "0"
		})
	}
	eventually(t, "limit without the houses", func() bool { return populationLimit(t, buyer) == before })
	for _, parcel := range []string{home, site} {
		if h := scenery(t, buyer, "houses", parcel); h != nil {
			t.Fatalf("removed house on the map = %v", h)
		}
	}
	balanced(0, 300)
	balanced(1, 1150)
	balanced(2, 450)
}
