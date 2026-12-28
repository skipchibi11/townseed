//go:build integration

package tests

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/building/internal/application"
	"github.com/townseed/townseed/services/building/internal/domain"
	"github.com/townseed/townseed/services/building/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/building/internal/presentation/http"
)

type building struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

// newBuilding の時計では、現実の1時間がゲーム内の1日になる。
func newBuilding(t *testing.T) *building {
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	b := &building{T: t, pool: openDatabase(t, "rent_payments, rents, houses, reference_prices, parcels, outbox, processed_events"), now: epoch}
	b.service = application.NewService(persistence.NewStore(b.pool), func() time.Time { return b.now }, domain.Calendar{Epoch: epoch, Rate: 24})
	b.handler = httpapi.NewHandler(b.service, b.pool, authenticate, slog.New(slog.DiscardHandler))
	return b
}

func newID() string { return uuid.New().String() }

func newEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: newID(), Type: eventType + ".v1", Data: fmt.Appendf(nil, format, args...)}
}

func (b *building) handle(event application.InboundEvent) error {
	return b.service.HandleEvent(b.Context(), event)
}

// send は、同じイベントを同時に2回、別のイベントとしてもう1回届ける。
func (b *building) send(eventType, format string, args ...any) {
	b.Helper()
	event := newEvent(eventType, format, args...)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := b.handle(event); err != nil {
				b.Errorf("%s: %v", eventType, err)
			}
		})
	}
	wg.Wait()
	if err := b.handle(newEvent(eventType, format, args...)); err != nil {
		b.Fatalf("%s again: %v", eventType, err)
	}
}

// deliver は、代金の結果を届ける。
func (b *building) deliver(name, id string) {
	b.Helper()
	b.send("wallet.hold_"+name, `{"holdId":%q,"reason":"insufficient_funds"}`, id)
}

func (b *building) changeOwner(parcel, owner, use string, version int) {
	b.Helper()
	if owner == "" {
		b.send("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":null,"use":null,"version":%d}`, parcel, version)
		return
	}
	b.send("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":%q,"use":%q,"version":%d}`, parcel, owner, use, version)
}

func (b *building) parcel(owner, use string) string {
	b.Helper()
	id := newID()
	b.changeOwner(id, owner, use, 1)
	return id
}

func (b *building) build(player, parcel, key string) (int, map[string]any) {
	b.Helper()
	return call(b.T, b.handler, player, "POST", "/v1/houses", fmt.Sprintf(`{"parcelId":%q}`, parcel), "Idempotency-Key", key)
}

func (b *building) mustBuild(player string) (house, parcel string) {
	b.Helper()
	parcel = b.parcel(player, "residential")
	code, body := b.build(player, parcel, newID())
	if code != 202 || body["status"] != "pending" || body["price"] != 300.0 || body["completesAt"] != nil {
		b.Fatalf("build = %d %v", code, body)
	}
	return body["id"].(string), parcel
}

// completedHouse は、今から3日後に完成し、支払いも済んだ家を建てる。
func (b *building) completedHouse(player string) (house, parcel string) {
	b.Helper()
	house, parcel = b.mustBuild(player)
	b.deliver("placed", house)
	b.deliver("settled", house)
	b.now = b.now.Add(3 * time.Hour)
	b.complete(1)
	return house, parcel
}

func (b *building) complete(want int) {
	b.Helper()
	if n, err := b.service.CompleteDueHouses(b.Context()); err != nil || n != want {
		b.Fatalf("completed %d, %v; want %d", n, err, want)
	}
}

func (b *building) resend(want int) {
	b.Helper()
	if n, err := b.service.ResendStalled(b.Context()); err != nil || n != want {
		b.Fatalf("resent %d, %v; want %d", n, err, want)
	}
}

func (b *building) houses(player string) []any {
	b.Helper()
	code, body := call(b.T, b.handler, player, "GET", "/v1/houses", "")
	houses, ok := body["houses"].([]any)
	if code != 200 || !ok || body["price"] != 300.0 || body["rent"] != 20.0 || body["residentsPerHouse"] != 15.0 || body["seconds"] != 3*86400.0 {
		b.Fatalf("houses = %d %v", code, body)
	}
	return houses
}

func (b *building) expectHouse(player, id, status string, occupied bool) map[string]any {
	b.Helper()
	for _, h := range b.houses(player) {
		if h := h.(map[string]any); h["id"] == id {
			if h["status"] != status || h["occupied"] != occupied {
				b.Fatalf("house = %v, want %s, occupied %t", h, status, occupied)
			}
			return h
		}
	}
	b.Fatalf("%s does not have the house", player)
	return nil
}

// expectSent は、指定した内容のイベントの数を確かめる。
func (b *building) expectSent(eventType, data string, want int) {
	b.Helper()
	if n := count(b.T, b.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND envelope->'data' = $2::jsonb", eventType+".v1", data); n != want {
		b.Fatalf("%s %s = %d, want %d", eventType, data, n, want)
	}
}

func (b *building) expectError(name string, wantStatus int, wantCode string, status int, body map[string]any) {
	b.Helper()
	failure, _ := body["error"].(map[string]any)
	if status != wantStatus || failure["code"] != wantCode {
		b.Errorf("%s: %d %v, want %d %s", name, status, body, wantStatus, wantCode)
	}
}

func (b *building) price(date int, prices map[string]int) {
	b.Helper()
	var list string
	for parcel, price := range prices {
		if list != "" {
			list += ","
		}
		list += fmt.Sprintf(`{"parcelId":%q,"price":%d}`, parcel, price)
	}
	b.send("land.reference_prices_updated", `{"date":%d,"prices":[%s]}`, date, list)
}

func (b *building) requestRent(date, population int) (rent string) {
	b.Helper()
	rent = newID()
	b.send("building.rent_requested", `{"rentId":%q,"date":%d,"population":%d}`, rent, date, population)
	return rent
}

// payment は、その日の家賃の支払いのIDを返す。なければ空になる。
func (b *building) payment(house string, date int) (id string) {
	b.Helper()
	if err := b.pool.QueryRow(b.Context(), "SELECT coalesce((SELECT id::text FROM rent_payments WHERE house_id = $1 AND date = $2), '')", house, date).Scan(&id); err != nil {
		b.Fatal(err)
	}
	return id
}

func TestConstruction(t *testing.T) {
	b := newBuilding(t)
	house, parcel := b.mustBuild("alice")
	b.expectSent("wallet.hold_requested", fmt.Sprintf(`{"holdId":%q,"payerId":"alice","payee":{"kind":"operator"},"amount":300,"purpose":"house_construction"}`, house), 1)
	b.now = b.now.Add(time.Hour)
	b.deliver("placed", house)
	b.expectSent("wallet.settlement_requested", fmt.Sprintf(`{"holdId":%q}`, house), 1)
	if h := b.expectHouse("alice", house, "building", false); h["startedAt"] != 86400.0 || h["completesAt"] != 4*86400.0 {
		t.Fatalf("house = %v", h)
	}
	b.expectSent("building.house_updated", fmt.Sprintf(`{"houseId":%q,"parcelId":%q,"completed":false,"version":1}`, house, parcel), 1)

	b.now = b.now.Add(3*time.Hour - time.Second)
	b.complete(0)
	b.now = b.now.Add(time.Second)
	b.complete(1) // 支払いの結果が遅れていても完成する
	b.complete(0)
	b.deliver("settled", house)
	b.expectHouse("alice", house, "completed", false)
	b.expectSent("building.house_updated", fmt.Sprintf(`{"houseId":%q,"parcelId":%q,"completed":true,"version":2}`, house, parcel), 1)
	if n := count(t, b.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'building.house_updated.v1'"); n != 2 {
		t.Fatalf("announcements = %d, want 2", n)
	}

	// 代金を確保できなければ取り消され、やり直せる
	cancelled, parcel := b.mustBuild("bob")
	b.deliver("rejected", cancelled)
	if h := b.expectHouse("bob", cancelled, "cancelled", false); h["cancelReason"] != "insufficient_funds" {
		t.Fatalf("house = %v", h)
	}
	if err := b.handle(newEvent("wallet.hold_placed", `{"holdId":%q}`, cancelled)); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}
	if code, body := b.build("bob", parcel, newID()); code != 202 || len(b.houses("bob")) != 1 {
		t.Fatalf("build = %d %v", code, body)
	}
}

func TestRequests(t *testing.T) {
	b := newBuilding(t)
	field, others := b.parcel("alice", "farmland"), b.parcel("bob", "residential")
	parcel, used := b.parcel("alice", "residential"), newID()
	b.build("alice", parcel, used)
	for _, tt := range []struct {
		name, parcel, key string
		status            int
		code              string
	}{
		{"農地", field, newID(), 409, "not_residential"},
		{"ほかのプレイヤーの区画", others, newID(), 403, "not_owner"},
		{"知らない区画", newID(), newID(), 404, "parcel_not_found"},
		{"IDの形が違う", "x", newID(), 404, "parcel_not_found"},
		{"2軒目", parcel, newID(), 409, "house_exists"},
		{"キーの使い回し", field, used, 422, "idempotency_key_reused"},
		{"キーがない", parcel, "", 400, "idempotency_key_required"},
	} {
		code, body := b.build("alice", tt.parcel, tt.key)
		b.expectError(tt.name, tt.status, tt.code, code, body)
	}

	// 同時に求めても1軒だけ。同じキーの再送には同じ結果を返す
	raced, same := b.parcel("carol", "residential"), newID()
	var wg sync.WaitGroup
	for i := range 20 {
		key := newID()
		if i%2 == 0 {
			key = same
		}
		wg.Go(func() {
			if code, body := b.build("carol", raced, key); code != 202 && code != 409 {
				t.Errorf("got %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := count(t, b.pool, "SELECT count(*) FROM houses WHERE parcel_id = $1", raced); n != 1 {
		t.Fatalf("houses = %d, want 1", n)
	}
	if n := count(t, b.pool, "SELECT count(*) FROM outbox WHERE envelope->'data'->>'payerId' = 'carol'"); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

// 人が住む家は、人口÷15軒だけ、参考地価の高い順、同じなら完成が早い順に決まる。空き家には払わない。
func TestRent(t *testing.T) {
	b := newBuilding(t)
	oldest, oldestParcel := b.completedHouse("alice") // 3日目に完成
	middle, middleParcel := b.completedHouse("bob")   // 6日目
	newest, newestParcel := b.completedHouse("carol") // 9日目
	unknown, _ := b.completedHouse("dave")            // 12日目。地価が届いていない
	b.price(12, map[string]int{oldestParcel: 500, middleParcel: 500, newestParcel: 600})
	b.price(11, map[string]int{oldestParcel: 900}) // 古い通知は使わない

	rent := b.requestRent(12, 44) // 2軒と、端数の14人
	for house, want := range map[string]bool{newest: true, oldest: true, middle: false, unknown: false} {
		if got := b.payment(house, 12) != ""; got != want {
			t.Fatalf("house %s is paid: %t, want %t", house, got, want)
		}
	}
	b.expectHouse("carol", newest, "completed", true)
	b.expectHouse("bob", middle, "completed", false)
	first, second := b.payment(newest, 12), b.payment(oldest, 12)
	b.expectSent("wallet.hold_requested", fmt.Sprintf(`{"holdId":%q,"payer":{"kind":"residents"},"payee":{"kind":"player","playerId":"carol"},"amount":20,"purpose":"house_rent"}`, first), 1)

	// すべての家の結果が決まるまで答えない。払えなかった家の分は合計に含めない
	b.deliver("placed", first)
	b.expectSent("wallet.settlement_requested", fmt.Sprintf(`{"holdId":%q}`, first), 1)
	answer := fmt.Sprintf(`{"rentId":%q,"paid":20}`, rent)
	b.expectSent("building.rent_completed", answer, 0)
	b.deliver("rejected", second)
	b.expectSent("building.rent_completed", answer, 1)
	b.deliver("settled", first)
	b.expectSent("building.rent_completed", answer, 1)
	b.send("building.rent_requested", `{"rentId":%q,"date":12,"population":44}`, rent)
	b.expectSent("building.rent_completed", answer, 3) // 再送には同じ答えを返す
	b.expectHouse("alice", oldest, "completed", true)  // 払えなかった日も、住民は住んでいる
	if n := count(t, b.pool, "SELECT count(*) FROM rent_payments"); n != 2 {
		t.Fatalf("payments = %d, want 2", n)
	}

	// 次の日は決め直す。払えなかった分は繰り越さない
	b.price(13, map[string]int{middleParcel: 700})
	b.requestRent(13, 20)
	if b.payment(middle, 13) == "" || b.payment(newest, 13) != "" || b.payment(oldest, 13) != "" {
		t.Fatal("houses were not chosen again")
	}
	b.expectHouse("carol", newest, "completed", false)

	// 全員が家に住んでも、家の数までしか払わない。住む人がいなければすぐに答える
	b.requestRent(14, 400)
	if n := count(t, b.pool, "SELECT count(*) FROM rent_payments WHERE date = 14"); n != 4 {
		t.Fatalf("payments = %d, want 4", n)
	}
	b.expectSent("building.rent_completed", fmt.Sprintf(`{"rentId":%q,"paid":0}`, b.requestRent(15, 14)), 2)

	// 同じ日に、別の依頼で二重に払わない
	if err := b.handle(newEvent("building.rent_requested", `{"rentId":%q,"date":15,"population":400}`, newID())); err == nil {
		t.Fatal("the same day was accepted twice")
	}
	if n := count(t, b.pool, "SELECT count(*) FROM rent_payments WHERE date = 15"); n != 0 {
		t.Fatalf("payments = %d, want 0", n)
	}
}

// その日の始まりまでに完成した家だけに払う。完成の処理が遅れていても、期限で判断する。
func TestRentAfterDowntime(t *testing.T) {
	b := newBuilding(t)
	house, _ := b.mustBuild("alice")
	b.now = b.now.Add(30 * time.Minute)
	b.deliver("placed", house) // 0日目の12時に始まり、3日目の12時に完成する
	b.now = b.now.Add(100 * time.Hour)
	b.requestRent(3, 100)
	b.requestRent(4, 100)
	if b.payment(house, 3) != "" || b.payment(house, 4) == "" {
		t.Fatal("the rent does not follow the completion")
	}
	b.complete(1)
}

// 多くの家の結果が同時に届いても、合計は1回だけ、正しく答える。
func TestConcurrentRentResults(t *testing.T) {
	b := newBuilding(t)
	const houses = 30
	for i := range houses {
		house, _ := b.mustBuild(fmt.Sprintf("p%d", i))
		if err := b.handle(newEvent("wallet.hold_placed", `{"holdId":%q}`, house)); err != nil {
			t.Fatal(err)
		}
	}
	b.now = b.now.Add(3 * time.Hour)
	b.complete(houses)
	rent := b.requestRent(3, houses*15)
	rows, err := b.pool.Query(t.Context(), "SELECT id::text FROM rent_payments")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	var wg sync.WaitGroup
	for i, id := range ids {
		name := "wallet.hold_placed"
		if i%3 == 0 {
			name = "wallet.hold_rejected"
		}
		wg.Go(func() {
			if err := b.handle(newEvent(name, `{"holdId":%q,"reason":"insufficient_funds"}`, id)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	b.expectSent("building.rent_completed", fmt.Sprintf(`{"rentId":%q,"paid":%d}`, rent, 20*20), 1)
	if n := count(t, b.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'building.rent_completed.v1'"); len(ids) != houses || n != 1 {
		t.Fatalf("payments = %d, answers = %d", len(ids), n)
	}
}

// 建築中は売れず、完成した家は買い手に渡る。運営が買い取ると撤去し、建て直した家の版は続きから数える。
func TestTransfer(t *testing.T) {
	b := newBuilding(t)
	house, parcel := b.mustBuild("alice")
	version := 1
	ask := func(inUse bool) {
		t.Helper()
		version++
		purchase := newID()
		b.send("land.transfer_requested", `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)
		b.expectSent("building.transfer_checked", fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"inUse":%t}`, purchase, parcel, inUse), 2)
		if inUse {
			version++
			b.send("land.transfer_cancelled", `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)
		}
	}
	ask(true) // 代金の確保待ち
	b.deliver("placed", house)
	ask(true) // 建築中
	b.now = b.now.Add(3 * time.Hour)
	b.complete(1)
	ask(true) // 支払い待ち
	b.deliver("settled", house)
	ask(false)
	version++
	b.changeOwner(parcel, "bob", "residential", version)
	if len(b.houses("alice")) != 0 {
		t.Fatal("the seller still has the house")
	}
	b.expectHouse("bob", house, "completed", false)
	b.requestRent(3, 20)
	b.expectSent("wallet.hold_requested", fmt.Sprintf(`{"holdId":%q,"payer":{"kind":"residents"},"payee":{"kind":"player","playerId":"bob"},"amount":20,"purpose":"house_rent"}`, b.payment(house, 3)), 1)

	ask(false)
	version++
	b.changeOwner(parcel, "", "", version)
	b.expectSent("building.house_updated", fmt.Sprintf(`{"houseId":%q,"parcelId":%q,"completed":false,"removed":true,"version":3}`, house, parcel), 1)
	b.requestRent(4, 20)
	if len(b.houses("bob")) != 0 || b.payment(house, 4) != "" {
		t.Fatal("the removed house remains")
	}
	b.deliver("placed", b.payment(house, 3)) // 撤去の前の日の家賃は、最後まで払う

	version++
	b.changeOwner(parcel, "carol", "residential", version)
	code, body := b.build("carol", parcel, newID())
	if code != 202 {
		t.Fatalf("build = %d %v", code, body)
	}
	b.deliver("placed", body["id"].(string))
	b.expectSent("building.house_updated", fmt.Sprintf(`{"houseId":%q,"parcelId":%q,"completed":false,"version":4}`, body["id"], parcel), 1)

	// 売買の手続き中は建てられない
	empty := b.parcel("dave", "residential")
	purchase := newID()
	b.send("land.transfer_requested", `{"purchaseId":%q,"parcelId":%q,"version":2}`, purchase, empty)
	b.expectSent("building.transfer_checked", fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"inUse":false}`, purchase, empty), 2)
	code, body = b.build("dave", empty, newID())
	b.expectError("売買の手続き中", 409, "parcel_in_transfer", code, body)
	b.send("land.transfer_cancelled", `{"purchaseId":%q,"parcelId":%q,"version":3}`, purchase, empty)
	if code, body = b.build("dave", empty, newID()); code != 202 {
		t.Fatalf("build after the cancellation = %d %v", code, body)
	}
}

func TestResendStalled(t *testing.T) {
	b := newBuilding(t)
	wait := func(eventType, id string) {
		t.Helper()
		b.resend(0) // 依頼した直後は待つ
		b.now = b.now.Add(application.StalledAfter)
		b.resend(1)
		b.resend(0)
		if n := count(t, b.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType+".v1", id); n != 2 {
			t.Fatalf("%s = %d, want 2", eventType, n)
		}
		if n := count(t, b.pool, "SELECT count(DISTINCT envelope->'data') FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType+".v1", id); n != 1 {
			t.Fatalf("%s was resent with %d different contents", eventType, n)
		}
	}
	house, _ := b.mustBuild("alice")
	wait("wallet.hold_requested", house)
	b.deliver("placed", house)
	wait("wallet.settlement_requested", house)
	b.deliver("settled", house)
	b.now = b.now.Add(4 * time.Hour)
	b.complete(1)
	b.resend(0)

	b.requestRent(4, 20)
	payment := b.payment(house, 4)
	wait("wallet.hold_requested", payment)
	b.deliver("placed", payment)
	wait("wallet.settlement_requested", payment)
	b.deliver("settled", payment)
	b.now = b.now.Add(time.Hour)
	b.resend(0)
}

func TestEventsFromOthers(t *testing.T) {
	b := newBuilding(t)
	for _, name := range []string{"placed", "rejected", "settled"} {
		b.deliver(name, newID())
	}
	for name, data := range map[string]string{
		"IDのない家賃": `{"date":1,"population":20}`,
		"負の人口":    fmt.Sprintf(`{"rentId":%q,"date":1,"population":-1}`, newID()),
	} {
		if err := b.handle(newEvent("building.rent_requested", "%s", data)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

func TestDatabaseConstraints(t *testing.T) {
	b := newBuilding(t)
	b.completedHouse("alice")
	b.requestRent(3, 20)
	for name, statement := range map[string]string{
		"同じ区画の2軒目":   `INSERT INTO houses SELECT gen_random_uuid(), parcel_id, player_id, gen_random_uuid(), price, status, cancel_reason, paid, started_at, completes_at, version, requested_at FROM houses`,
		"同じ日の2回目の家賃": `INSERT INTO rent_payments SELECT gen_random_uuid(), rent_id, house_id, date, payee_id, amount, status, requested_at FROM rent_payments`,
		"同じ日の2つ目の依頼": "INSERT INTO rents SELECT gen_random_uuid(), date, population, paid FROM rents",
		"0シードの家賃":    "UPDATE rent_payments SET amount = 0",
	} {
		if _, err := b.pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s is allowed", name)
		}
	}
}
