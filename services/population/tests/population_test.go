//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/population/internal/application"
	"github.com/townseed/townseed/services/population/internal/domain"
	"github.com/townseed/townseed/services/population/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/population/internal/presentation/http"
)

type population struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

// newPopulation の時計は10日目の12時から始まり、現実の1時間がゲーム内の1日になる。
func newPopulation(t *testing.T) *population {
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	p := &population{T: t, pool: openDatabase(t, "purchases, days, parcels, houses, outbox, processed_events"), now: epoch.Add(10*time.Hour + 30*time.Minute)}
	p.service = application.NewService(persistence.NewStore(p.pool), func() time.Time { return p.now }, domain.Calendar{Epoch: epoch, Rate: 24})
	p.handler = httpapi.NewHandler(p.service, p.pool, authenticate, slog.New(slog.DiscardHandler))
	return p
}

// send は、同じイベントを同時に2回、別のイベントとしてもう1回届ける。
func (p *population) send(eventType, format string, args ...any) {
	p.Helper()
	event := application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := p.service.HandleEvent(p.Context(), event); err != nil {
				p.Error(err)
			}
		})
	}
	wg.Wait()
	event.ID = uuid.New().String()
	if err := p.service.HandleEvent(p.Context(), event); err != nil {
		p.Fatal(err)
	}
}

func (p *population) advance(want int) {
	p.Helper()
	if n, err := p.service.Advance(p.Context()); err != nil || n != want {
		p.Fatalf("advanced %d days, %v; want %d", n, err, want)
	}
}

// issue は、今日の発行を終える。
func (p *population) issue() {
	p.Helper()
	var id string
	if err := p.pool.QueryRow(p.Context(), "SELECT allowance_id::text FROM days WHERE issued IS NULL").Scan(&id); err != nil {
		p.Fatal(err)
	}
	p.send("wallet.allowance_completed.v1", `{"allowanceId":%q,"issued":600}`, id)
}

// payRent は、今日の家賃の支払いを終える。
func (p *population) payRent() {
	p.Helper()
	var id string
	if err := p.pool.QueryRow(p.Context(), "SELECT rent_id::text FROM days WHERE rent_id IS NOT NULL AND rent_paid IS NULL").Scan(&id); err != nil {
		p.Fatal(err)
	}
	p.send("building.rent_completed.v1", `{"rentId":%q,"paid":20}`, id)
}

// prepare は、今日の発行と家賃を終え、住民が買い物をできるようにする。
func (p *population) prepare() {
	p.Helper()
	p.issue()
	p.advance(0)
	p.payRent()
}

// waiting は、結果を待つ買い物のIDと、欲しい数の合計を返す。
func (p *population) waiting() (id string, wanted int64) {
	p.Helper()
	err := p.pool.QueryRow(p.Context(), `SELECT p.id::text, sum((i->>'quantity')::bigint)::bigint FROM purchases p
		JOIN outbox o ON o.aggregate_id = p.id::text AND o.id = (SELECT max(id) FROM outbox WHERE aggregate_id = p.id::text),
		jsonb_array_elements(envelope->'data'->'items') i WHERE bought IS NULL GROUP BY 1`).Scan(&id, &wanted)
	if err != nil {
		p.Fatal(err)
	}
	return id, wanted
}

// buy は、待っている買い物でboughtだけ買えたことにする。
func (p *population) buy(want, bought int64) {
	p.Helper()
	id, wanted := p.waiting()
	if wanted != want {
		p.Fatalf("wanted %d, want %d", wanted, want)
	}
	p.send("shop.purchase_completed.v1", `{"purchaseId":%q,"bought":%d}`, id, bought)
}

func (p *population) expect(want string) {
	p.Helper()
	code, body := call(p.T, p.handler, "alice", "GET", "/v1/population", "")
	delete(body, "demands")
	if got, _ := json.Marshal(body); code != 200 || string(got) != want {
		p.Fatalf("got %d %s, want %s", code, got, want)
	}
}

func TestPopulation(t *testing.T) {
	p := newPopulation(t)
	if code, _ := call(t, p.handler, "alice", "GET", "/v1/population", ""); code != 503 {
		t.Fatalf("before the first day: %d", code)
	}
	p.advance(1) // 過去の日は作らず、今日から始める
	p.advance(0)
	p.expect(`{"limit":20,"population":20,"satisfaction":null}`)
	_, body := call(t, p.handler, "alice", "GET", "/v1/population", "")
	if got, _ := json.Marshal(body["demands"]); string(got) != `[{"item":"flour","quantity":4},{"item":"bread","quantity":4},{"item":"tomato_sauce","quantity":4},{"item":"vegetable_soup","quantity":4},{"item":"strawberry_jam","quantity":4}]` {
		t.Fatalf("demands = %s", got)
	}

	// 上限は、所有者のいる区画の数で決まる。同じ区画の通知が重なっても1つと数える
	parcel := uuid.New().String()
	p.send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"alice","use":"farmland","version":1}`, parcel)
	p.send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"bob","use":"farmland","version":2}`, parcel)
	p.expect(`{"limit":25,"population":20,"satisfaction":null}`)
	// 運営が買い取ると数えない。遅れて届いた古い通知では戻らず、次の所有者が決まるとまた数える
	p.send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":null,"use":null,"version":4}`, parcel)
	p.send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"bob","use":"farmland","version":3}`, parcel)
	p.expect(`{"limit":20,"population":20,"satisfaction":null}`)
	p.send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"carol","use":"business","version":5}`, parcel)
	p.expect(`{"limit":25,"population":20,"satisfaction":null}`)

	// 完成した住宅は、空き家でも上限を増やす。建築中と撤去の後は数えず、古い通知では戻らない
	for _, tt := range []struct {
		fields         string
		version, limit int
	}{{`"completed":false`, 1, 25}, {`"completed":true`, 2, 40}, {`"completed":false,"removed":true`, 3, 25}, {`"completed":true`, 2, 25}, {`"completed":true`, 5, 40}, {`"completed":false,"removed":true`, 6, 25}} {
		p.send("building.house_updated.v1", `{"houseId":%q,"parcelId":%q,%s,"version":%d}`, uuid.New().String(), parcel, tt.fields, tt.version)
		p.expect(fmt.Sprintf(`{"limit":%d,"population":20,"satisfaction":null}`, tt.limit))
	}

	// 住民は、発行を受け取り、家賃を払ってから、過ぎた時間の分をまとめて買う
	requests := func(wantRents, wantPurchases int) {
		t.Helper()
		p.advance(0)
		p.advance(0)
		rents := count(t, p.pool, `SELECT count(*) FROM outbox o JOIN days d ON o.aggregate_id = d.rent_id::text
			WHERE o.envelope->>'eventType' = 'building.rent_requested.v1' AND o.envelope->'data' = '{"date":10,"population":20}'::jsonb || jsonb_build_object('rentId', d.rent_id)`)
		if purchases := count(t, p.pool, "SELECT count(*) FROM purchases"); rents != wantRents || purchases != wantPurchases {
			t.Fatalf("rents = %d, purchases = %d; want %d, %d", rents, purchases, wantRents, wantPurchases)
		}
	}
	requests(0, 0)
	p.issue()
	requests(1, 0)
	p.payRent()
	requests(1, 1)
	p.buy(10, 6)
	p.advance(0)
	p.expect(`{"limit":25,"population":20,"satisfaction":null}`)

	// 日付が変わっても、残りの分の結果が届くまで次の日へ進まない
	p.now = p.now.Add(30 * time.Minute)
	p.advance(0)
	p.expect(`{"limit":25,"population":20,"satisfaction":null}`)
	p.buy(10, 6)
	p.advance(1)
	p.expect(`{"limit":25,"population":21,"satisfaction":60}`)
	p.prepare()
	p.now = p.now.Add(time.Hour)
	p.advance(0)
	p.buy(21, 6)
	p.advance(1)
	p.expect(`{"limit":25,"population":20,"satisfaction":28}`)
}

// 1時間ごとに分けて買っても、1日の合計は需要に一致する。
func TestHourlyPurchases(t *testing.T) {
	p := newPopulation(t)
	p.now = p.now.Truncate(time.Hour)
	p.advance(1)
	p.prepare()
	for range 24 {
		p.now = p.now.Add(time.Hour / 24)
		p.advance(0)
		if n := count(t, p.pool, "SELECT count(*) FROM purchases WHERE bought IS NULL"); n == 1 {
			id, wanted := p.waiting()
			if wanted > 5 {
				t.Fatalf("wanted %d in an hour", wanted)
			}
			p.send("shop.purchase_completed.v1", `{"purchaseId":%q,"bought":%d}`, id, wanted)
		}
	}
	p.advance(1)
	p.expect(`{"limit":20,"population":20,"satisfaction":100}`) // 上限に達していて増えない
	if n := count(t, p.pool, "SELECT count(*) FROM days WHERE date = 10 AND wanted = 20 AND bought = 20 AND hours = 24"); n != 1 {
		t.Fatal("the day does not match the demand")
	}
}

// 停止中に過ぎた日は、複数の処理が同時に動いても1日ずつ進み、発行も買い物も1回だけ依頼する。
func TestAdvanceAfterDowntime(t *testing.T) {
	p := newPopulation(t)
	p.advance(1)
	p.now = p.now.Add(5 * time.Hour)
	together := func() (total int) {
		t.Helper()
		var wg sync.WaitGroup
		var mu sync.Mutex
		for range 5 {
			wg.Go(func() {
				n, err := p.service.Advance(t.Context())
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				defer mu.Unlock()
				total += n
			})
		}
		wg.Wait()
		return total
	}
	for range 5 {
		if n := together(); n != 0 {
			t.Fatalf("advanced %d days without the allowance", n)
		}
		p.issue()
		if n := together(); n != 0 {
			t.Fatalf("advanced %d days without the rent", n)
		}
		p.payRent()
		if n := together(); n != 0 {
			t.Fatalf("advanced %d days without the purchase", n)
		}
		p.buy(20, 0)
		if n := together(); n != 1 {
			t.Fatalf("advanced %d days, want 1", n)
		}
	}
	p.issue()
	together()
	p.payRent()
	together()
	p.buy(10, 0) // 今日の12時までの分
	if n := count(t, p.pool, "SELECT count(*) FROM days WHERE date BETWEEN 10 AND 15"); n != 6 {
		t.Fatalf("days = %d, want 6", n)
	}
	if n := count(t, p.pool, `SELECT count(DISTINCT d.date) FROM days d JOIN outbox o ON o.aggregate_id = d.allowance_id::text
		WHERE o.envelope->>'eventType' = 'wallet.allowance_requested.v1'
		AND o.envelope->'data' = jsonb_build_object('allowanceId', d.allowance_id, 'amount', 600, 'limit', 4200)`); n != 6 {
		t.Fatalf("days with a request = %d, want 6", n)
	}
	if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' LIKE '%_requested.v1'"); n != 18 {
		t.Fatalf("requests = %d, want 18", n)
	}
	// 人口は、日が始まるたびに1回だけ知らせる
	if n := count(t, p.pool, `SELECT count(*) FROM outbox o JOIN days d
		ON o.envelope->'data' = jsonb_build_object('population', d.population, 'version', d.date + 1)
		WHERE o.aggregate_id = 'population' AND o.envelope->>'eventType' = 'population.population_updated.v1'`); n != 6 {
		t.Fatalf("notices = %d, want 6", n)
	}
	if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE aggregate_id = 'population'"); n != 6 {
		t.Fatalf("all notices = %d, want 6", n)
	}
}

// 1秒ごとに日を進める処理が最後の日をロックしていても、再送は飛ばされず、終わるのを待って行われる。
func TestResendWaitsForTheLastDay(t *testing.T) {
	p := newPopulation(t)
	p.advance(1)
	p.now = p.now.Add(application.StalledAfter)
	tx, err := p.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM days FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	resent := make(chan int, 1)
	go func() {
		n, err := p.service.ResendStalled(t.Context())
		if err != nil {
			t.Error(err)
		}
		resent <- n
	}()
	select {
	case n := <-resent:
		t.Fatalf("resent %d without waiting", n)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := <-resent; n != 1 {
		t.Fatalf("resent %d, want 1", n)
	}
}

func TestResendStalled(t *testing.T) {
	p := newPopulation(t)
	resend := func(want int) {
		t.Helper()
		if n, err := p.service.ResendStalled(t.Context()); err != nil || n != want {
			t.Fatalf("resent %d, %v; want %d", n, err, want)
		}
	}
	p.advance(1)
	resend(0)
	p.now = p.now.Add(application.StalledAfter)
	resend(1)
	resend(0)
	if n := count(t, p.pool, "SELECT count(DISTINCT envelope->'data') FROM outbox WHERE envelope->>'eventType' = 'wallet.allowance_requested.v1'"); n != 1 {
		t.Fatalf("resent with %d different contents", n)
	}
	var id string
	if err := p.pool.QueryRow(t.Context(), "SELECT allowance_id::text FROM days").Scan(&id); err != nil {
		t.Fatal(err)
	}
	p.send("wallet.allowance_completed.v1", `{"allowanceId":%q,"issued":600}`, uuid.New().String()) // 知らないID
	p.send("wallet.allowance_completed.v1", `{"allowanceId":%q,"issued":0}`, id)
	p.now = p.now.Add(application.StalledAfter)
	resend(0)
	if n := count(t, p.pool, "SELECT count(*) FROM days WHERE issued = 0"); n != 1 {
		t.Fatal("result is not saved")
	}

	p.advance(0)
	var rent string
	if err := p.pool.QueryRow(t.Context(), "SELECT rent_id::text FROM days").Scan(&rent); err != nil {
		t.Fatal(err)
	}
	resend(0)
	p.now = p.now.Add(application.StalledAfter)
	resend(1)
	resend(0)
	if n := count(t, p.pool, "SELECT count(DISTINCT envelope->'data') FROM outbox WHERE aggregate_id = $1", rent); n != 1 {
		t.Fatalf("rent was resent with %d different contents", n)
	}
	p.send("building.rent_completed.v1", `{"rentId":%q,"paid":20}`, uuid.New().String()) // 知らないID
	p.send("building.rent_completed.v1", `{"rentId":%q,"paid":0}`, rent)
	p.now = p.now.Add(application.StalledAfter)
	resend(0)
	if n := count(t, p.pool, "SELECT count(*) FROM days WHERE rent_paid = 0"); n != 1 {
		t.Fatal("rent is not saved")
	}

	p.advance(0)
	purchase, wanted := p.waiting()
	resend(0)
	p.now = p.now.Add(application.StalledAfter)
	resend(1)
	resend(0)
	if n := count(t, p.pool, "SELECT count(DISTINCT envelope->'data') FROM outbox WHERE aggregate_id = $1", purchase); n != 1 {
		t.Fatalf("purchase was resent with %d different contents", n)
	}
	p.send("shop.purchase_completed.v1", `{"purchaseId":%q,"bought":3}`, uuid.New().String()) // 知らないID
	p.buy(wanted, 3)
	p.now = p.now.Add(application.StalledAfter)
	resend(0)
	if n := count(t, p.pool, "SELECT count(*) FROM days WHERE wanted = $1 AND bought = 3", wanted); n != 1 {
		t.Fatal("purchase is not recorded once")
	}
}

func TestDatabaseConstraints(t *testing.T) {
	p := newPopulation(t)
	p.advance(1)
	p.prepare()
	p.advance(0)
	for name, statement := range map[string]string{
		"下限を下回る人口":     "UPDATE days SET population = 19",
		"欲しい数を超える買い物":  "UPDATE days SET bought = 1",
		"同じ日の2つ目の記録":   "INSERT INTO days SELECT date, population, wanted, bought, gen_random_uuid(), issued, requested_at, hours FROM days",
		"依頼していない家賃":    "UPDATE days SET rent_id = NULL",
		"負の家賃":         "UPDATE days SET rent_paid = -1",
		"24時間を超える買い物":  "UPDATE days SET hours = 25",
		"同時に待つ2つ目の買い物": "INSERT INTO purchases SELECT gen_random_uuid(), date, 20, 21, 1, NULL, requested_at FROM purchases",
		"同じ時間の2つ目の買い物": "INSERT INTO purchases SELECT gen_random_uuid(), date, from_hour, to_hour, wanted, 0, requested_at FROM purchases",
		"欲しい数より多く買えた":  "UPDATE purchases SET bought = wanted + 1",
	} {
		if _, err := p.pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s is allowed", name)
		}
	}
}
