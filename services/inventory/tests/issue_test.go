//go:build integration

package tests

import (
	"errors"
	"testing"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
)

func issue(id, owner, lines string) application.InboundEvent {
	return newEvent("inventory.issue_requested.v1", `{"issueId":%q,"ownerId":%q,"lines":[%s]}`, id, owner, lines)
}

func receipt(id, owner, item string, quantity int) application.InboundEvent {
	return newEvent("inventory.receipt_requested.v1", `{"receiptId":%q,"ownerId":%q,"item":%q,"quantity":%d}`, id, owner, item, quantity)
}

const soup = `{"item":"potato","quantity":3},{"item":"carrot","quantity":3}`

func (i inventory) expectStock(player, item string, want int) {
	i.Helper()
	if n := count(i.T, i.pool, "SELECT coalesce(sum(on_hand), 0) FROM stocks WHERE player_id = $1 AND item_id = $2", player, item); n != want {
		i.Fatalf("%s has %d %s, want %d", player, n, item, want)
	}
}

func (i inventory) expectRejection(id, reason string, want int) {
	i.Helper()
	if n := count(i.T, i.pool, `SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.issue_rejected.v1'
		AND aggregate_id = $1 AND envelope->'data'->>'reason' = $2`, id, reason); n != want {
		i.Fatalf("rejected with %s = %d, want %d", reason, n, want)
	}
}

// 材料を出庫し、完成品を入庫する。重複配信でも再送でも1回だけ動く。
func TestIssueAndReceipt(t *testing.T) {
	i := newInventory(t)
	i.send(receipt(newID(), "alice", "potato", 5), receipt(newID(), "alice", "carrot", 4))

	used, made := newID(), newID()
	i.sendAll(issue(used, "alice", soup))
	i.sendAll(receipt(made, "alice", "vegetable_soup", 2))
	// 品目の順序が違っても同じ依頼とみなす
	i.send(issue(used, "alice", `{"item":"carrot","quantity":3},{"item":"potato","quantity":3}`), receipt(made, "alice", "vegetable_soup", 2))
	i.expectStock("alice", "potato", 2)
	i.expectStock("alice", "carrot", 1)
	i.expectStock("alice", "vegetable_soup", 2)
	i.expectEvents("inventory.issue_completed.v1", used, 2)
	i.expectEvents("inventory.receipt_completed.v1", made, 2)

	// 加工品も市場に出せる
	listed := newID()
	i.send(reserve(listed, "alice", "vegetable_soup", 2))
	i.expectEvents("inventory.reservation_placed.v1", listed, 1)
}

// 材料が1つでも足りなければ何も減らさず、後から足りても最初の結果を返す。
func TestRejectedIssue(t *testing.T) {
	i := newInventory(t, "alice")
	short, unknown, reserved := newID(), newID(), newID()
	i.send(receipt(newID(), "alice", "carrot", 3), receipt(newID(), "alice", "potato", 2))
	i.sendAll(issue(short, "alice", soup))
	i.send(receipt(newID(), "alice", "potato", 1), issue(short, "alice", soup))
	i.expectRejection(short, "insufficient_stock", 2)
	i.expectStock("alice", "carrot", 3)
	i.expectStock("alice", "potato", 3)

	i.send(issue(unknown, "alice", `{"item":"carrot","quantity":1},{"item":"gold","quantity":1}`))
	i.expectRejection(unknown, "unknown_item", 1)
	i.expectStock("alice", "carrot", 3)

	// 出品中の分は使えない
	i.send(reserve(newID(), "alice", "wheat", 95), issue(reserved, "alice", `{"item":"wheat","quantity":6}`))
	i.expectRejection(reserved, "insufficient_stock", 1)
	i.expectWheat("alice", 100, 95)
}

// 処理できない依頼は、処理済みにならず、在庫も変えない。
func TestInvalidIssuesAndReceipts(t *testing.T) {
	i := newInventory(t, "alice")
	used, made := newID(), newID()
	i.send(issue(used, "alice", `{"item":"wheat","quantity":6}`), receipt(made, "alice", "flour", 3))
	for name, tt := range map[string]struct {
		event application.InboundEvent
		want  error
	}{
		"品目のない出庫":    {issue(newID(), "alice", ""), domain.ErrInvalidIssue},
		"負の出庫":       {issue(newID(), "alice", `{"item":"wheat","quantity":-1}`), domain.ErrInvalidIssue},
		"条件の違う出庫の再送": {issue(used, "alice", `{"item":"wheat","quantity":7}`), nil},
		"持ち主の違う再送":   {issue(used, "bob", `{"item":"wheat","quantity":6}`), nil},
		"負の入庫":       {receipt(newID(), "alice", "flour", -1), domain.ErrInvalidReceipt},
		"知らない品目の入庫":  {receipt(newID(), "alice", "gold", 1), domain.ErrUnknownItem},
		"条件の違う入庫の再送": {receipt(made, "alice", "flour", 4), nil},
	} {
		err := i.service.HandleEvent(t.Context(), tt.event)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s: got %v", name, err)
		}
		if count(t, i.pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", tt.event.ID) != 0 {
			t.Errorf("%s: marked as processed", name)
		}
	}
	i.expectWheat("alice", 94, 0)
	i.expectStock("alice", "flour", 3)
}

// 同じ材料を逆の順で同時に求め、移転と入庫も重なっても、止まらずにある分だけを使う。
func TestConcurrentIssues(t *testing.T) {
	i := newInventory(t, "alice")
	listed := newID()
	i.send(receipt(newID(), "alice", "carrot", 100), reserve(listed, "alice", "wheat", 40))
	var events []application.InboundEvent
	for range 10 {
		events = append(events,
			issue(newID(), "alice", `{"item":"wheat","quantity":8},{"item":"carrot","quantity":1}`),
			issue(newID(), "alice", `{"item":"carrot","quantity":1},{"item":"wheat","quantity":8}`),
			transfer(newID(), listed, "bob", 4),
			receipt(newID(), "alice", "flour", 3))
	}
	i.sendAll(events...)
	// 引当の40個を除く60個から、8個ずつ7回だけ出庫できる
	i.expectWheat("alice", 4, 0)
	i.expectWheat("bob", 40, 0)
	i.expectStock("alice", "carrot", 93)
	i.expectStock("alice", "flour", 30)
	if n := count(t, i.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.issue_rejected.v1'"); n != 13 {
		t.Fatalf("rejected = %d, want 13", n)
	}
}
