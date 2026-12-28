//go:build integration

package tests

import (
	"errors"
	"testing"
	"uuid"

	"github.com/townseed/townseed/services/wallet/internal/application"
	"github.com/townseed/townseed/services/wallet/internal/domain"
)

func allowance(id string, amount, limit int) application.InboundEvent {
	return newEvent("wallet.allowance_requested.v1", `{"allowanceId":%q,"amount":%d,"limit":%d}`, id, amount, limit)
}

func residentsHold(id, payee string, amount int) application.InboundEvent {
	return newEvent("wallet.hold_requested.v1",
		`{"holdId":%q,"payer":{"kind":"residents"},"payee":{"kind":"player","playerId":%q},"amount":%d,"purpose":"shop_sale"}`, id, payee, amount)
}

func (w wallet) expectResidents(balance, held int) {
	w.Helper()
	if n := count(w.T, w.pool, "SELECT count(*) FROM accounts WHERE kind = 'residents' AND balance = $1 AND held = $2", balance, held); n != 1 {
		w.Fatalf("residents: want balance %d, held %d; got %d", balance, held, count(w.T, w.pool, "SELECT balance FROM accounts WHERE kind = 'residents'"))
	}
}

func (w wallet) expectIssued(id string, amount, times int) {
	w.Helper()
	got := count(w.T, w.pool, `SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'wallet.allowance_completed.v1'
		AND aggregate_id = $1 AND (envelope->'data'->>'issued')::bigint = $2`, id, amount)
	if got != times {
		w.Fatalf("%d issued = %d times, want %d", amount, got, times)
	}
	w.expectEvents("wallet.allowance_completed.v1", id, times)
}

// 住民への発行は、重複配信でも再送でも1回だけで、残高の上限を超えない。
func TestAllowance(t *testing.T) {
	w := newWallet(t, "alice")
	first, second, third := uuid.New().String(), uuid.New().String(), uuid.New().String()
	w.sendAll(allowance(first, 600, 1000), allowance(first, 600, 1000))
	w.expectResidents(600, 0)
	w.expectIssued(first, 600, 2)

	w.send(allowance(second, 600, 1000)) // 上限までの残りだけを発行する
	w.expectResidents(1000, 0)
	w.expectIssued(second, 400, 1)
	w.send(allowance(third, 600, 1000))
	w.expectIssued(third, 0, 1)

	// 残高が減った後の再送でも、最初と同じ結果を返し、発行し直さない
	sale := uuid.New().String()
	w.send(residentsHold(sale, "alice", 900))
	w.expectResidents(1000, 900)
	held := uuid.New().String()
	w.send(allowance(held, 600, 1000)) // 確保中の金額も残高に含める
	w.expectIssued(held, 0, 1)
	w.send(newEvent("wallet.settlement_requested.v1", `{"holdId":%q}`, sale), allowance(second, 600, 1000), allowance(third, 600, 1000))
	w.expectResidents(100, 0)
	w.expectIssued(second, 400, 2)
	w.expectIssued(third, 0, 2)

	for name, event := range map[string]application.InboundEvent{
		"条件の違う再送": allowance(first, 601, 1000),
		"0の発行":    allowance(uuid.New().String(), 0, 1000),
		"上限がない":   allowance(uuid.New().String(), 1, 0),
		"IDがない":   allowance("", 1, 1),
	} {
		if err := w.service.HandleEvent(t.Context(), event); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	w.expectResidents(100, 0)
}

// 別の日の分が同時に届いても、上限を超えて発行しない。
func TestConcurrentAllowances(t *testing.T) {
	w := newWallet(t)
	var events []application.InboundEvent
	for range 10 {
		events = append(events, allowance(uuid.New().String(), 300, 1000))
	}
	w.sendAll(events...)
	w.expectResidents(1000, 0)
	if n := count(t, w.pool, "SELECT sum(issued) FROM allowances"); n != 1000 {
		t.Fatalf("issued = %d, want 1000", n)
	}
}

// 住民は、残高の範囲でだけプレイヤーに支払える。
func TestResidentsPayments(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	early := uuid.New().String()
	w.send(residentsHold(early, "alice", 1))
	w.expectEvents("wallet.hold_rejected.v1", early, 1) // 発行の前は買えない
	w.send(allowance(uuid.New().String(), 100, 700))

	// 残高を超える買い物が同時に起きても、使える範囲だけを確保する。その間の発行とも待ち合わない
	var events []application.InboundEvent
	for i := range 10 {
		events = append(events, residentsHold(uuid.New().String(), []string{"alice", "bob"}[i%2], 30), hold(uuid.New().String(), "alice", "", 1))
	}
	w.sendAll(events...)
	w.expectResidents(100, 90)
	rows, err := w.pool.Query(t.Context(), "SELECT id::text FROM holds WHERE payer_kind = 'residents' AND status = 'placed' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var placed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		placed = append(placed, id)
	}
	if len(placed) != 3 {
		t.Fatalf("placed = %d, want 3", len(placed))
	}
	w.sendAll(settle(placed[0]), settle(placed[1]), release(placed[2]), allowance(uuid.New().String(), 100, 700))
	w.expectResidents(140, 0)
	received := count(t, w.pool, "SELECT sum(balance) FROM accounts WHERE kind = 'player'")
	if received != 2060 {
		t.Fatalf("players have %d, want 2060", received)
	}

	id := uuid.New().String()
	w.send(residentsHold(id, "bob", 40), settle(id))
	_, body := call(t, w.handler, "bob", "GET", "/v1/account/transactions", "")
	if last := body["transactions"].([]any)[0].(map[string]any); last["amount"] != 40.0 || last["reason"] != "shop_sale" {
		t.Fatalf("transaction = %v", last)
	}

	request := func(payer string) application.InboundEvent {
		return newEvent("wallet.hold_requested.v1", `{"holdId":%q,%s,"payee":{"kind":"player","playerId":"bob"},"amount":1,"purpose":"shop_sale"}`,
			uuid.New().String(), payer)
	}
	for name, event := range map[string]application.InboundEvent{
		"運営の口座からの確保":  request(`"payer":{"kind":"operator"}`),
		"支払う側が2つ":     request(`"payerId":"alice","payer":{"kind":"residents"}`),
		"payerのプレイヤー": request(`"payer":{"kind":"player","playerId":"alice"}`),
		"支払う側がない":     request(`"other":1`),
		"住民への支払い": newEvent("wallet.hold_requested.v1", `{"holdId":%q,"payerId":"alice","payee":{"kind":"residents"},"amount":1,"purpose":"gift"}`,
			uuid.New().String()),
	} {
		if err := w.service.HandleEvent(t.Context(), event); !errors.Is(err, domain.ErrInvalidHold) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func taxedSale(id, payee string, amount, tax int) application.InboundEvent {
	return newEvent("wallet.hold_requested.v1",
		`{"holdId":%q,"payer":{"kind":"residents"},"payee":{"kind":"player","playerId":%q},"amount":%d,"tax":%d,"purpose":"shop_sale"}`, id, payee, amount, tax)
}

// 売上税は、支払いと同時に1回だけ店主から運営へ移り、代金とは別に履歴に残る。
func TestSalesTax(t *testing.T) {
	w := newWallet(t, "alice", "bob")
	w.send(allowance(uuid.New().String(), 700, 700))
	operator := func() int { return count(t, w.pool, "SELECT balance FROM accounts WHERE kind = 'operator'") }
	before := operator()

	id := uuid.New().String()
	w.send(taxedSale(id, "alice", 95, 9))
	w.expectAccount("alice", 1000, 0)
	if got := operator(); got != before {
		t.Fatalf("operator before the payment = %d, want %d", got, before)
	}
	// 重複配信でも、別のイベントとしての再送でも、税は1回だけ
	event := settle(id)
	w.sendAll(event, event, settle(id), settle(id))
	w.expectAccount("alice", 1086, 0)
	w.expectResidents(605, 0)
	if got := operator(); got != before+9 {
		t.Fatalf("operator = %d, want %d", got, before+9)
	}
	_, body := call(t, w.handler, "alice", "GET", "/v1/account/transactions", "")
	history := body["transactions"].([]any)
	if len(history) != 3 {
		t.Fatalf("transactions = %v", history)
	}
	for i, want := range []struct {
		amount float64
		reason string
	}{{-9, "sales_tax"}, {95, "shop_sale"}} {
		if got := history[i].(map[string]any); got["amount"] != want.amount || got["reason"] != want.reason {
			t.Errorf("transaction %d = %v, want %v", i, got, want)
		}
	}

	// 解除した確保からは回収しない
	released := uuid.New().String()
	w.send(taxedSale(released, "alice", 50, 5), release(released))
	w.expectAccount("alice", 1086, 0)

	// 同時の支払い、店主自身の支払い、運営からの発行が重なっても、待ち合わずに合計が合う
	var requests, payments []application.InboundEvent
	for i := range 20 {
		id := uuid.New().String()
		requests = append(requests, taxedSale(id, []string{"alice", "bob"}[i%2], 20, 2))
		payments = append(payments, settle(id))
	}
	for range 5 {
		id := uuid.New().String()
		requests = append(requests, hold(id, "alice", "", 1))
		payments = append(payments, settle(id), allowance(uuid.New().String(), 1, 10_000))
	}
	w.sendAll(requests...)
	w.sendAll(payments...)
	w.expectAccount("alice", 1086+10*18-5, 0)
	w.expectAccount("bob", 1000+10*18, 0)
	w.expectResidents(605-400+5, 0)
	if got := operator(); got != before+9+40+5-5 {
		t.Fatalf("operator = %d, want %d", got, before+9+40)
	}

	if err := w.service.HandleEvent(t.Context(), taxedSale(id, "alice", 95, 8)); err == nil {
		t.Error("resend with a different tax is accepted")
	}
	for name, event := range map[string]application.InboundEvent{
		"負の税":    taxedSale(uuid.New().String(), "alice", 10, -1),
		"代金と同じ税": taxedSale(uuid.New().String(), "alice", 10, 10),
	} {
		if err := w.service.HandleEvent(t.Context(), event); !errors.Is(err, domain.ErrInvalidHold) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// 住民と名乗るプレイヤーがいても、住民の口座とは混ざらない。
func TestPlayerNamedResidents(t *testing.T) {
	w := newWallet(t, "residents", "alice")
	id := uuid.New().String()
	w.send(hold(id, "residents", "alice", 10), settle(id), allowance(uuid.New().String(), 5, 5))
	w.expectAccount("residents", 990, 0)
	w.expectResidents(5, 0)
	if code, _ := call(t, w.handler, "", "GET", "/v1/account", ""); code == 200 {
		t.Fatal("shared account is visible")
	}
}
