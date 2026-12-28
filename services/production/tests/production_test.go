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

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/internal/domain"
	"github.com/townseed/townseed/services/production/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/production/internal/presentation/http"
)

type production struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

// newProduction の時計では、現実の1時間がゲーム内の1日になる。
func newProduction(t *testing.T) *production {
	epoch := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	p := &production{T: t, pool: openDatabase(t, "runs, workshops, parcels, outbox, processed_events"), now: epoch}
	p.service = application.NewService(persistence.NewStore(p.pool), func() time.Time { return p.now }, domain.Calendar{Epoch: epoch, Rate: 24})
	p.handler = httpapi.NewHandler(p.service, p.pool, authenticate, slog.New(slog.DiscardHandler))
	return p
}

func newID() string { return uuid.New().String() }

func newEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: newID(), Type: eventType + ".v1", Data: fmt.Appendf(nil, format, args...)}
}

// result は、加工場か製造のIDから、WalletかInventoryの結果を作る。
func result(name, id string) application.InboundEvent {
	reason := "insufficient_stock"
	if name == "wallet.hold_rejected" {
		reason = "insufficient_funds"
	}
	return newEvent(name, `{"holdId":%q,"issueId":%q,"receiptId":%q,"reason":%q}`, id, id, id, reason)
}

func (p *production) handle(event application.InboundEvent) error {
	return p.service.HandleEvent(p.Context(), event)
}

// deliver は、同じ結果を、同じイベントとして同時に2回、別のイベントとしてもう1回届ける。
func (p *production) deliver(name, id string) {
	p.Helper()
	event := result(name, id)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := p.handle(event); err != nil {
				p.Errorf("%s: %v", name, err)
			}
		})
	}
	wg.Wait()
	if err := p.handle(result(name, id)); err != nil {
		p.Fatalf("%s again: %v", name, err)
	}
}

func (p *production) parcel(owner, use string) string {
	p.Helper()
	id := newID()
	if err := p.handle(newEvent("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":%q,"use":%q,"version":1}`, id, owner, use)); err != nil {
		p.Fatal(err)
	}
	return id
}

func (p *production) install(player, parcel, key string) (int, map[string]any) {
	p.Helper()
	return call(p.T, p.handler, player, "POST", "/v1/workshops", fmt.Sprintf(`{"parcelId":%q}`, parcel), "Idempotency-Key", key)
}

func (p *production) start(player, workshop, recipe string, batches int, key string) (int, map[string]any) {
	p.Helper()
	return call(p.T, p.handler, player, "POST", "/v1/workshops/"+workshop+"/runs",
		fmt.Sprintf(`{"recipe":%q,"batches":%d}`, recipe, batches), "Idempotency-Key", key)
}

func (p *production) mustInstall(player string) (workshop, parcel string) {
	p.Helper()
	parcel = p.parcel(player, "business")
	code, body := p.install(player, parcel, newID())
	if code != 202 || body["status"] != "pending" || body["price"] != 200.0 {
		p.Fatalf("install = %d %v", code, body)
	}
	return body["id"].(string), parcel
}

func (p *production) readyWorkshop(player string) string {
	p.Helper()
	id, _ := p.mustInstall(player)
	p.deliver("wallet.hold_placed", id)
	return id
}

func (p *production) mustStart(player, workshop, recipe string, batches int) string {
	p.Helper()
	code, body := p.start(player, workshop, recipe, batches, newID())
	if code != 202 || body["status"] != "awaiting_materials" || body["completesAt"] != nil {
		p.Fatalf("start = %d %v", code, body)
	}
	return body["id"].(string)
}

func (p *production) finish(want int) {
	p.Helper()
	if n, err := p.service.FinishDueRuns(p.Context()); err != nil || n != want {
		p.Fatalf("finished %d, %v; want %d", n, err, want)
	}
}

func (p *production) resend(want int) {
	p.Helper()
	if n, err := p.service.ResendStalled(p.Context()); err != nil || n != want {
		p.Fatalf("resent %d, %v; want %d", n, err, want)
	}
}

func (p *production) expectRun(player, id, status string) map[string]any {
	p.Helper()
	code, body := call(p.T, p.handler, player, "GET", "/v1/runs/"+id, "")
	if code != 200 || body["status"] != status {
		p.Fatalf("run = %d %v, want %s", code, body, status)
	}
	return body
}

func (p *production) workshops(player string) []any {
	p.Helper()
	code, body := call(p.T, p.handler, player, "GET", "/v1/workshops", "")
	workshops, ok := body["workshops"].([]any)
	if code != 200 || !ok || body["price"] != 200.0 {
		p.Fatalf("workshops = %d %v", code, body)
	}
	return workshops
}

func (p *production) expectRequests(eventType, id string, want int) {
	p.Helper()
	if n := count(p.T, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType+".v1", id); n != want {
		p.Fatalf("%s = %d, want %d", eventType, n, want)
	}
}

func (p *production) expectError(name string, wantStatus int, wantCode string, status int, body map[string]any) {
	p.Helper()
	failure, _ := body["error"].(map[string]any)
	if status != wantStatus || failure["code"] != wantCode {
		p.Errorf("%s: %d %v, want %d %s", name, status, body, wantStatus, wantCode)
	}
}

func TestProduction(t *testing.T) {
	p := newProduction(t)
	workshop, parcel := p.mustInstall("alice")
	code, body := p.start("alice", workshop, "vegetable_soup", 1, newID())
	p.expectError("代金の確保前", 409, "workshop_not_ready", code, body)

	p.deliver("wallet.hold_placed", workshop)
	p.expectRequests("wallet.settlement_requested", workshop, 1)
	run := p.mustStart("alice", workshop, "vegetable_soup", 3) // 支払いを待たずに使える
	p.deliver("wallet.hold_settled", workshop)

	p.deliver("inventory.issue_completed", run)
	p.now = p.now.Add(90*time.Minute - time.Second)
	p.finish(0)
	if body := p.expectRun("alice", run, "in_progress"); body["completesAt"] != 1.5*86400 || body["output"] != 6.0 {
		t.Fatalf("run = %v", body)
	}
	p.now = p.now.Add(time.Second)
	p.finish(1)
	p.finish(0)
	p.expectRun("alice", run, "storing")
	p.deliver("inventory.receipt_completed", run)
	p.expectRun("alice", run, "completed")

	for _, request := range []struct{ eventType, want string }{
		{"inventory.issue_requested", `{"issueId": "` + run + `", "ownerId": "alice", "lines": [{"item": "potato", "quantity": 9}, {"item": "carrot", "quantity": 9}]}`},
		{"inventory.receipt_requested", `{"receiptId": "` + run + `", "ownerId": "alice", "item": "vegetable_soup", "quantity": 6}`},
	} {
		if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND envelope->'data' = $2::jsonb", request.eventType+".v1", request.want); n != 1 {
			t.Errorf("%s = %d, want 1", request.eventType, n)
		}
	}
	workshops := p.workshops("alice")
	if len(workshops) != 1 {
		t.Fatalf("workshops = %v", workshops)
	}
	if w := workshops[0].(map[string]any); w["parcelId"] != parcel || w["status"] != "ready" || w["run"].(map[string]any)["id"] != run {
		t.Fatalf("workshop = %v", w)
	}

	// 終わると次を始められ、最新の製造として見える
	next := p.mustStart("alice", workshop, "flour", 1)
	if w := p.workshops("alice")[0].(map[string]any); w["run"].(map[string]any)["id"] != next {
		t.Fatalf("workshop = %v", w)
	}
}

func TestRejectedInstallation(t *testing.T) {
	p := newProduction(t)
	id, parcel := p.mustInstall("alice")
	p.deliver("wallet.hold_rejected", id)
	if w := p.workshops("alice")[0].(map[string]any); w["status"] != "cancelled" || w["cancelReason"] != "insufficient_funds" {
		t.Fatalf("workshop = %v", w)
	}
	if err := p.handle(result("wallet.hold_placed", id)); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}

	// やり直せて、一覧には新しい方だけが出る
	code, body := p.install("alice", parcel, newID())
	if workshops := p.workshops("alice"); code != 202 || len(workshops) != 1 || workshops[0].(map[string]any)["id"] != body["id"] {
		t.Fatalf("install = %d %v, workshops = %v", code, body, workshops)
	}
}

func TestRejectedRun(t *testing.T) {
	p := newProduction(t)
	workshop := p.readyWorkshop("alice")
	run := p.mustStart("alice", workshop, "bread", 10)
	p.deliver("inventory.issue_rejected", run)
	if body := p.expectRun("alice", run, "rejected"); body["rejectReason"] != "insufficient_stock" {
		t.Fatalf("run = %v", body)
	}
	p.now = p.now.Add(1000 * time.Hour)
	p.finish(0)
	p.mustStart("alice", workshop, "bread", 1)
}

func TestRequests(t *testing.T) {
	p := newProduction(t)
	field, others := p.parcel("alice", "farmland"), p.parcel("bob", "business")
	workshop := p.readyWorkshop("alice")
	used := newID()
	if code, body := p.start("alice", workshop, "flour", 1, used); code != 202 {
		t.Fatalf("start = %d %v", code, body)
	}
	installed := newID()
	parcel := p.parcel("alice", "business")
	p.install("alice", parcel, installed)

	for _, tt := range []struct {
		name, parcel, key string
		status            int
		code              string
	}{
		{"農地", field, newID(), 409, "not_business"},
		{"ほかのプレイヤーの区画", others, newID(), 403, "not_owner"},
		{"知らない区画", newID(), newID(), 404, "parcel_not_found"},
		{"IDの形が違う", "x", newID(), 404, "parcel_not_found"},
		{"2つ目の設置", parcel, newID(), 409, "workshop_exists"},
		{"キーの使い回し", field, installed, 422, "idempotency_key_reused"},
		{"キーがない", parcel, "", 400, "idempotency_key_required"},
	} {
		code, body := p.install("alice", tt.parcel, tt.key)
		p.expectError(tt.name, tt.status, tt.code, code, body)
	}
	for _, tt := range []struct {
		name, player, workshop, recipe string
		batches                        int
		key                            string
		status                         int
		code                           string
	}{
		{"製造中", "alice", workshop, "flour", 1, newID(), 409, "workshop_busy"},
		{"ほかのプレイヤーの加工場", "bob", workshop, "flour", 1, newID(), 403, "not_owner"},
		{"知らない加工場", "alice", newID(), "flour", 1, newID(), 404, "workshop_not_found"},
		{"知らないレシピ", "alice", workshop, "gold", 1, newID(), 422, "unknown_recipe"},
		{"0回", "alice", workshop, "flour", 0, newID(), 422, "invalid_batches"},
		{"11回", "alice", workshop, "flour", 11, newID(), 422, "invalid_batches"},
		{"キーの使い回し", "alice", workshop, "flour", 2, used, 422, "idempotency_key_reused"},
	} {
		code, body := p.start(tt.player, tt.workshop, tt.recipe, tt.batches, tt.key)
		p.expectError(tt.name, tt.status, tt.code, code, body)
	}

	run := p.workshops("alice")
	if len(run) != 2 || len(p.workshops("bob")) != 0 {
		t.Fatalf("alice sees %v, bob sees %v", run, p.workshops("bob"))
	}
	var id string
	if err := p.pool.QueryRow(t.Context(), "SELECT id::text FROM runs").Scan(&id); err != nil {
		t.Fatal(err)
	}
	code, body := call(t, p.handler, "bob", "GET", "/v1/runs/"+id, "")
	p.expectError("ほかのプレイヤーの製造", 404, "run_not_found", code, body)
	if _, body := call(t, p.handler, "alice", "GET", "/v1/recipes", ""); len(body["recipes"].([]any)) != 5 {
		t.Fatalf("recipes = %v", body)
	}
}

// 同時に求めても、加工場も製造も1つだけ。同じキーの再送には同じ結果を返す。
func TestConcurrentRequests(t *testing.T) {
	p := newProduction(t)
	parcel := p.parcel("alice", "business")
	race := func(request func(key string) (int, map[string]any)) {
		t.Helper()
		var wg sync.WaitGroup
		same := newID()
		for i := range 20 {
			key := newID()
			if i%2 == 0 {
				key = same
			}
			wg.Go(func() {
				if code, body := request(key); code != 202 && code != 409 {
					t.Errorf("got %d %v", code, body)
				}
			})
		}
		wg.Wait()
	}
	race(func(key string) (int, map[string]any) { return p.install("alice", parcel, key) })
	if n := count(t, p.pool, "SELECT count(*) FROM workshops"); n != 1 {
		t.Fatalf("workshops = %d, want 1", n)
	}
	workshop := p.workshops("alice")[0].(map[string]any)["id"].(string)
	p.deliver("wallet.hold_placed", workshop)

	race(func(key string) (int, map[string]any) { return p.start("alice", workshop, "flour", 1, key) })
	if n := count(t, p.pool, "SELECT count(*) FROM runs"); n != 1 {
		t.Fatalf("runs = %d, want 1", n)
	}
	if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.issue_requested.v1'"); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

// 停止している間に期限を過ぎた製造は、復旧後に1回だけ完成する。複数の処理が同時に探しても重ならない。
func TestFinishAfterDowntime(t *testing.T) {
	p := newProduction(t)
	const runs = 120 // 1回にまとめて処理する件数を超える
	for i := range runs {
		player := fmt.Sprintf("p%d", i)
		workshop, _ := p.mustInstall(player)
		if err := p.handle(result("wallet.hold_placed", workshop)); err != nil {
			t.Fatal(err)
		}
		if err := p.handle(result("inventory.issue_completed", p.mustStart(player, workshop, "flour", 1+i%2))); err != nil {
			t.Fatal(err)
		}
	}
	p.now = p.now.Add(30 * time.Minute)
	p.finish(runs / 2)
	p.now = p.now.Add(100 * time.Hour)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := p.service.FinishDueRuns(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := count(t, p.pool, "SELECT count(DISTINCT aggregate_id) FROM outbox WHERE envelope->>'eventType' = 'inventory.receipt_requested.v1'"); n != runs {
		t.Fatalf("finished = %d, want %d", n, runs)
	}
	if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.receipt_requested.v1'"); n != runs {
		t.Fatalf("receipts = %d, want %d", n, runs)
	}
}

func TestResendStalled(t *testing.T) {
	p := newProduction(t)
	wait := func() {
		t.Helper()
		p.resend(0) // 依頼した直後は待つ
		p.now = p.now.Add(application.StalledAfter)
		p.resend(1)
		p.resend(0)
	}
	workshop, _ := p.mustInstall("alice")
	wait()
	p.expectRequests("wallet.hold_requested", workshop, 2)
	p.deliver("wallet.hold_placed", workshop)
	wait()
	p.expectRequests("wallet.settlement_requested", workshop, 2)
	p.deliver("wallet.hold_settled", workshop)

	run := p.mustStart("alice", workshop, "flour", 1)
	wait()
	p.expectRequests("inventory.issue_requested", run, 2)
	p.deliver("inventory.issue_completed", run)
	p.now = p.now.Add(time.Hour)
	p.resend(0) // 製造中は何も依頼しない
	p.finish(1)
	wait()
	p.expectRequests("inventory.receipt_requested", run, 2)
	p.deliver("inventory.receipt_completed", run)
	p.now = p.now.Add(time.Hour)
	p.resend(0)
}

func TestEventsFromOthers(t *testing.T) {
	p := newProduction(t)
	for _, name := range []string{"wallet.hold_placed", "wallet.hold_rejected", "wallet.hold_settled",
		"inventory.issue_completed", "inventory.issue_rejected", "inventory.receipt_completed"} {
		p.deliver(name, newID())
	}
	// 古い通知で、新しい所有者と用途を上書きしない。同じ版の再通知でも変わらない
	id := newID()
	for _, data := range []string{`"ownerId":"alice","use":"business","version":2`, `"ownerId":"bob","use":"farmland","version":1`, `"ownerId":"alice","use":"business","version":2`} {
		if err := p.handle(newEvent("land.parcel_owner_changed", `{"parcelId":%q,`+data+`}`, id)); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := p.install("alice", id, newID()); code != 202 {
		t.Fatalf("install = %d %v", code, body)
	}
	// 用途のない古い通知は、農地とみなす
	old := newID()
	if err := p.handle(newEvent("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":"alice","version":1}`, old)); err != nil {
		t.Fatal(err)
	}
	code, body := p.install("alice", old, newID())
	p.expectError("用途のない通知", 409, "not_business", code, body)
}
