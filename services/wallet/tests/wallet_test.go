//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/wallet/internal/application"
	"github.com/townseed/townseed/services/wallet/internal/domain"
	"github.com/townseed/townseed/services/wallet/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/wallet/internal/presentation/http"
)

type wallet struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
}

func newWallet(t *testing.T, players ...string) wallet {
	pool := openDatabase(t, "accounts, holds, payouts, allowances, ledger_entries, outbox, processed_events")
	if _, err := pool.Exec(t.Context(), "INSERT INTO accounts (kind) VALUES ('operator'), ('residents')"); err != nil {
		t.Fatal(err)
	}
	service := application.NewService(persistence.NewStore(pool), time.Now, domain.StarterFunds)
	w := wallet{t, pool, service, httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))}
	for _, player := range players {
		w.send(registered(player))
	}
	t.Cleanup(func() { w.checkLedger() })
	return w
}

func newEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)}
}

func registered(player string) application.InboundEvent {
	return newEvent("player.registered.v1", `{"playerId":%q}`, player)
}

func hold(id, payer, payee string, amount int) application.InboundEvent {
	to := fmt.Sprintf(`{"kind":"player","playerId":%q}`, payee)
	if payee == "" {
		to = `{"kind":"operator"}`
	}
	return newEvent("wallet.hold_requested.v1", `{"holdId":%q,"payerId":%q,"payee":%s,"amount":%d,"purpose":"goods_purchase"}`, id, payer, to, amount)
}

func settle(id string) application.InboundEvent {
	return newEvent("wallet.settlement_requested.v1", `{"holdId":%q}`, id)
}

func release(id string) application.InboundEvent {
	return newEvent("wallet.release_requested.v1", `{"holdId":%q}`, id)
}

func (w wallet) send(events ...application.InboundEvent) {
	w.Helper()
	for _, e := range events {
		if err := w.service.HandleEvent(w.Context(), e); err != nil {
			w.Fatalf("%s: %v", e.Type, err)
		}
	}
}

// sendAll は、すべてのイベントを同時に2回ずつ配信する。
func (w wallet) sendAll(events ...application.InboundEvent) {
	w.Helper()
	var wg sync.WaitGroup
	for _, e := range events {
		for range 2 {
			wg.Go(func() {
				if err := w.service.HandleEvent(w.Context(), e); err != nil {
					w.Errorf("%s: %v", e.Type, err)
				}
			})
		}
	}
	wg.Wait()
}

func (w wallet) expectAccount(player string, balance, held int) {
	w.Helper()
	code, body := call(w.T, w.handler, player, "GET", "/v1/account", "")
	if code != 200 || body["balance"] != float64(balance) || body["held"] != float64(held) || body["available"] != float64(balance-held) {
		w.Fatalf("%s = %d %v, want balance %d, held %d", player, code, body, balance, held)
	}
}

func (w wallet) expectEvents(eventType, holdID string, want int) {
	w.Helper()
	got := count(w.T, w.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType, holdID)
	if got != want {
		w.Fatalf("%s = %d, want %d", eventType, got, want)
	}
}

// checkLedger は、どの操作の後でも成り立つべき残高、台帳、確保の関係を確認する。
func (w wallet) checkLedger() {
	for what, query := range map[string]string{
		"残高の合計が0でない": "SELECT coalesce(sum(balance), 0) FROM accounts",
		"台帳と残高が一致しない口座の数": `SELECT count(*) FROM accounts a WHERE balance <>
			(SELECT coalesce(sum(CASE WHEN to_account = a.id THEN amount ELSE -amount END), 0)
			 FROM ledger_entries WHERE a.id IN (from_account, to_account))`,
		"確保と一致しない口座の数": `SELECT count(*) FROM accounts a WHERE held <>
			(SELECT coalesce(sum(amount), 0) FROM holds WHERE payer_kind = a.kind AND payer_player_id = coalesce(a.player_id, '') AND status = 'placed')`,
	} {
		var n int
		// 後始末の時点ではテストのcontextが終わっているため、別のcontextを使う
		if err := w.pool.QueryRow(context.Background(), query).Scan(&n); err != nil || n != 0 {
			w.Errorf("%s: %d, %v", what, n, err)
		}
	}
}

func TestStarterFunds(t *testing.T) {
	w := newWallet(t)
	if code, body := call(t, w.handler, "alice", "GET", "/v1/account", ""); code != 404 || body["error"].(map[string]any)["code"] != "account_not_found" {
		t.Fatalf("before registration: %d %v", code, body)
	}
	// 重複配信でも再通知でも、発行は1回だけ
	w.sendAll(registered("alice"), registered("alice"), registered("bob"))
	w.expectAccount("alice", 1000, 0)
	w.expectAccount("bob", 1000, 0)
	if n := count(t, w.pool, "SELECT balance FROM accounts WHERE kind = 'operator'"); n != -2000 {
		t.Fatalf("operator = %d", n)
	}

	// 額を変えても、登録済みの口座は変わらない
	w.service = application.NewService(persistence.NewStore(w.pool), time.Now, 5000)
	w.send(registered("alice"), registered("carol"))
	w.expectAccount("alice", 1000, 0)
	w.expectAccount("carol", 5000, 0)
}

func TestHoldAndSettle(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	id := uuid.New().String()

	w.sendAll(hold(id, "alice", "bob", 300))
	w.expectAccount("alice", 1000, 300)
	w.expectEvents("wallet.hold_placed.v1", id, 1)

	w.sendAll(settle(id))
	w.expectAccount("alice", 700, 0)
	w.expectAccount("bob", 1300, 0)
	w.expectEvents("wallet.hold_settled.v1", id, 1)

	// 別のイベントとして再送された依頼には同じ結果を返し、通貨は動かさない
	w.send(hold(id, "alice", "bob", 300), settle(id))
	w.expectAccount("alice", 700, 0)
	w.expectAccount("bob", 1300, 0)
	w.expectEvents("wallet.hold_placed.v1", id, 2)
	w.expectEvents("wallet.hold_settled.v1", id, 2)

	toOperator := uuid.New().String()
	w.send(hold(toOperator, "alice", "", 700), settle(toOperator))
	w.expectAccount("alice", 0, 0)
	if n := count(t, w.pool, "SELECT balance FROM accounts WHERE kind = 'operator'"); n != -1300 {
		t.Fatalf("operator = %d", n)
	}
}

func TestRelease(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	id := uuid.New().String()
	w.send(hold(id, "alice", "bob", 1000))
	w.expectAccount("alice", 1000, 1000)
	w.sendAll(release(id))
	w.send(release(id))
	w.expectAccount("alice", 1000, 0)
	w.expectAccount("bob", 1000, 0)
	w.expectEvents("wallet.hold_released.v1", id, 2)
}

func TestRejectedHold(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	for _, tt := range []struct{ payer, payee, reason string }{
		{"alice", "bob", "insufficient_funds"},
		{"alice", "nobody", "account_not_found"},
		{"nobody", "bob", "account_not_found"},
	} {
		id := uuid.New().String()
		w.send(hold(id, tt.payer, tt.payee, 1001), hold(id, tt.payer, tt.payee, 1001))
		w.expectEvents("wallet.hold_rejected.v1", id, 2)
		if n := count(t, w.pool, "SELECT count(*) FROM outbox WHERE aggregate_id = $1 AND envelope->'data'->>'reason' = $2", id, tt.reason); n != 2 {
			t.Fatalf("%s to %s: %d events with %s", tt.payer, tt.payee, n, tt.reason)
		}
	}
	w.expectAccount("alice", 1000, 0)
}

// 処理できない依頼は、処理済みにならず、残高も変えない。
func TestInvalidRequests(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	settled, released, placed := uuid.New().String(), uuid.New().String(), uuid.New().String()
	w.send(hold(settled, "alice", "bob", 100), settle(settled))
	w.send(hold(released, "alice", "bob", 100), release(released))
	w.send(hold(placed, "alice", "bob", 100))

	early := settle(uuid.New().String())
	for name, tt := range map[string]struct {
		event application.InboundEvent
		want  error
	}{
		"支払い後の解除":    {release(settled), domain.ErrInvalidTransition},
		"解除後の支払い":    {settle(released), domain.ErrInvalidTransition},
		"存在しない確保":    {early, nil},
		"条件の違う再送":    {hold(placed, "alice", "bob", 101), nil},
		"自分への支払い":    {hold(uuid.New().String(), "alice", "alice", 1), domain.ErrInvalidHold},
		"負の金額":       {hold(uuid.New().String(), "alice", "bob", -1), domain.ErrInvalidHold},
		"プレイヤーIDがない": {registered(""), nil},
	} {
		err := w.service.HandleEvent(t.Context(), tt.event)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s: got %v", name, err)
		}
		if count(t, w.pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", tt.event.ID) != 0 {
			t.Errorf("%s: marked as processed", name)
		}
	}
	w.expectAccount("alice", 900, 100)
	w.expectAccount("bob", 1100, 0)
}

// 残高を超える確保を同時に求めても、使える範囲だけを確保する。
func TestConcurrentHolds(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	var events []application.InboundEvent
	for range 10 {
		events = append(events, hold(uuid.New().String(), "alice", "bob", 300))
	}
	w.sendAll(events...)
	w.expectAccount("alice", 1000, 900)
	if n := count(t, w.pool, "SELECT count(*) FROM holds WHERE status = 'rejected'"); n != 7 {
		t.Fatalf("rejected = %d, want 7", n)
	}
}

// 互いに支払い合い、同時に新しい確保と登録が起きても、待ち合って止まらない。
func TestConcurrentSettlements(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	var events []application.InboundEvent
	for i := range 10 {
		there, back, released := uuid.New().String(), uuid.New().String(), uuid.New().String()
		w.send(hold(there, "alice", "bob", 50), hold(back, "bob", "alice", 30), hold(released, "bob", "", 10))
		events = append(events, settle(there), settle(back), release(released),
			hold(uuid.New().String(), "alice", "", 1), registered(fmt.Sprintf("player-%d", i)))
	}
	w.sendAll(events...)
	w.expectAccount("alice", 800, 10)
	w.expectAccount("bob", 1200, 0)
}

func payout(id, payee string, amount int) application.InboundEvent {
	return newEvent("wallet.payout_requested.v1", `{"payoutId":%q,"payeeId":%q,"amount":%d,"purpose":"shop_sale"}`, id, payee, amount)
}

// 運営からの支払いは、重複配信でも再送でも1回だけ発行し、台帳に用途を残す。
func TestPayout(t *testing.T) {
	w := newWallet(t, "alice")
	id := uuid.New().String()
	// 別のイベントとしての再送が同時に届いても、1回だけ動く
	w.sendAll(payout(id, "alice", 200), payout(id, "alice", 200))
	w.send(payout(id, "alice", 200), payout(uuid.New().String(), "alice", 30))
	w.expectAccount("alice", 1230, 0)
	w.expectEvents("wallet.payout_completed.v1", id, 3)
	if n := count(t, w.pool, "SELECT balance FROM accounts WHERE kind = 'operator'"); n != -1230 {
		t.Fatalf("operator = %d", n)
	}
	_, body := call(t, w.handler, "alice", "GET", "/v1/account/transactions", "")
	if last := body["transactions"].([]any)[1].(map[string]any); last["amount"] != 200.0 || last["reason"] != "shop_sale" {
		t.Fatalf("transaction = %v", last)
	}

	for name, event := range map[string]application.InboundEvent{
		"条件の違う再送": payout(id, "alice", 201),
		"口座がない":   payout(uuid.New().String(), "nobody", 1),
		"0の支払い":   payout(uuid.New().String(), "alice", 0),
	} {
		if err := w.service.HandleEvent(t.Context(), event); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	w.expectAccount("alice", 1230, 0)

	// 口座ができた後の再配信で支払う
	early := payout(uuid.New().String(), "bob", 5)
	if err := w.service.HandleEvent(t.Context(), early); !errors.Is(err, application.ErrAccountNotFound) {
		t.Fatalf("got %v", err)
	}
	w.send(registered("bob"), early)
	w.expectAccount("bob", 1005, 0)
}

func TestTransactions(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	for i := range 50 {
		id := uuid.New().String()
		w.send(hold(id, "alice", "bob", i+1))
		if i%2 == 0 {
			w.send(settle(id))
		} else {
			w.send(release(id))
		}
	}
	for range 30 {
		id := uuid.New().String()
		w.send(hold(id, "bob", "alice", 1), settle(id))
	}

	const path = "/v1/account/transactions"
	var amounts []float64
	next := ""
	for page := 1; ; page++ {
		code, body := call(t, w.handler, "alice", "GET", path+next, "")
		if code != 200 || page > 2 {
			t.Fatalf("page %d = %d %v", page, code, body)
		}
		for _, item := range body["transactions"].([]any) {
			amounts = append(amounts, item.(map[string]any)["amount"].(float64))
		}
		if body["nextBefore"] == nil {
			break
		}
		next = fmt.Sprintf("?before=%.0f", body["nextBefore"])
	}
	// 初期資金1件、支払い25件、受け取り30件。解除した確保は現れない
	if len(amounts) != 56 || amounts[0] != 1 || amounts[30] != -49 || amounts[55] != 1000 {
		t.Fatalf("%d transactions: %v", len(amounts), amounts)
	}

	if code, body := call(t, w.handler, "nobody", "GET", path, ""); code != 200 || len(body["transactions"].([]any)) != 0 {
		t.Fatalf("nobody sees %d %v", code, body)
	}
	for _, before := range []string{"", "0", "-1", "x"} {
		if code, _ := call(t, w.handler, "alice", "GET", path+"?before="+before, ""); code != 400 {
			t.Fatalf("before=%q returned %d", before, code)
		}
	}
}

func TestDatabaseConstraints(t *testing.T) {
	w := newWallet(t, "alice")
	for name, statement := range map[string]string{
		"負の残高":      "UPDATE accounts SET balance = -1 WHERE player_id = 'alice'",
		"残高を超える確保":  "UPDATE accounts SET held = 1001 WHERE player_id = 'alice'",
		"2つ目の運営の口座": "INSERT INTO accounts (kind) VALUES ('operator')",
		"2つ目の住民の口座": "INSERT INTO accounts (kind) VALUES ('residents')",
		"住民の負の残高":   "UPDATE accounts SET balance = -1 WHERE kind = 'residents'",
	} {
		if _, err := w.pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s is allowed", name)
		}
	}
}
