//go:build integration

package tests

import (
	"errors"
	"testing"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
)

func issueReserved(id, reservation string, quantity int) application.InboundEvent {
	return newEvent("inventory.reserved_issue_requested.v1", `{"issueId":%q,"reservationId":%q,"quantity":%d}`, id, reservation, quantity)
}

// 引当済みの在庫を出庫する。重複配信でも再送でも1回だけ動き、残りは解除で戻る。
func TestReservedIssue(t *testing.T) {
	i := newInventory(t, "alice")
	shelf, sold := newID(), newID()
	i.send(reserve(shelf, "alice", "wheat", 60))
	i.sendAll(issueReserved(sold, shelf, 5))
	i.sendAll(issueReserved(newID(), shelf, 5), issueReserved(newID(), shelf, 10))
	i.send(issueReserved(sold, shelf, 5))
	i.expectWheat("alice", 80, 40)
	i.expectEvents("inventory.reserved_issue_completed.v1", shelf, 4)

	i.send(release(shelf), issueReserved(sold, shelf, 5)) // 解除の後でも、再送には最初の結果を返す
	i.expectWheat("alice", 80, 0)
	i.expectEvents("inventory.reserved_issue_completed.v1", shelf, 5)
}

// 処理できない出庫は、処理済みにならず、在庫も変えない。
func TestInvalidReservedIssues(t *testing.T) {
	i := newInventory(t, "alice")
	shelf, other, released, sold := newID(), newID(), newID(), newID()
	i.send(reserve(shelf, "alice", "wheat", 10), reserve(other, "alice", "wheat", 10), reserve(released, "alice", "wheat", 10), release(released))
	i.send(issueReserved(sold, shelf, 4))
	for name, tt := range map[string]struct {
		event application.InboundEvent
		want  error
	}{
		"残りを超える":   {issueReserved(newID(), shelf, 7), domain.ErrInsufficientReservation},
		"解除した引当":   {issueReserved(newID(), released, 1), domain.ErrInsufficientReservation},
		"0個":       {issueReserved(newID(), shelf, 0), domain.ErrInvalidIssue},
		"知らない引当":   {issueReserved(newID(), newID(), 1), nil},
		"数量の違う再送":  {issueReserved(sold, shelf, 5), nil},
		"別の引当での再送": {issueReserved(sold, other, 4), nil},
	} {
		err := i.service.HandleEvent(t.Context(), tt.event)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s: got %v", name, err)
		}
		if count(t, i.pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", tt.event.ID) != 0 {
			t.Errorf("%s: marked as processed", name)
		}
	}
	i.expectWheat("alice", 96, 16)
}
