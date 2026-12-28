package domain

import (
	"errors"
	"testing"
)

func TestBuild(t *testing.T) {
	for _, tt := range []struct {
		name   string
		parcel Parcel
		want   error
	}{
		{"自分の住宅地", Parcel{ID: "p", Owner: "alice", Residential: true}, nil},
		{"自分の農地", Parcel{ID: "p", Owner: "alice"}, ErrNotResidential},
		{"ほかのプレイヤーの住宅地", Parcel{ID: "p", Owner: "bob", Residential: true}, ErrNotOwner},
		{"売買の手続き中", Parcel{ID: "p", Owner: "alice", Residential: true, Transfer: "t"}, ErrInTransfer},
	} {
		h, err := tt.parcel.Build("h", "alice")
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", tt.name, err)
		}
		if err == nil && h != (House{ID: "h", Parcel: "p", Owner: "alice", Price: 300, Status: HousePending}) {
			t.Errorf("%s: %+v", tt.name, h)
		}
	}
}

func TestConstruction(t *testing.T) {
	h := House{Status: HousePending}
	if err := h.Complete(100 * Day); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("completed before the funds: %v", err)
	}
	if changed, err := h.FundsHeld(5*Day, Calendar{Rate: 24}); err != nil || !changed || h.StartedAt != 5*Day || h.CompletesAt != 8*Day {
		t.Fatalf("got %+v, %v", h, err)
	}
	// 重複した結果で、期限は延びない
	if changed, err := h.FundsHeld(6*Day, Calendar{Rate: 24}); err != nil || changed || h.CompletesAt != 8*Day {
		t.Fatalf("got %+v, %v", h, err)
	}
	if err := h.Complete(8*Day - 1); !errors.Is(err, ErrInvalidTransition) || h.Status != HouseBuilding {
		t.Fatalf("completed one second early: %v", err)
	}
	if err := h.Complete(8 * Day); err != nil || h.Status != HouseCompleted {
		t.Fatalf("got %+v, %v", h, err)
	}
	short := House{Status: HousePending}
	if _, err := short.FundsHeld(Day, Calendar{Rate: 24, MaxWorkSeconds: 60}); err != nil || short.CompletesAt != Day+60*24 {
		t.Fatalf("got %+v, %v", short, err)
	}
}

// どの状態からも、決まった順にだけ進む。すでに済んだ結果の再送では変わらない。
func TestTransitions(t *testing.T) {
	const changes, ignores = "changes", "ignores"
	outcome := func(changed bool, err error) string {
		switch {
		case err != nil:
			return ""
		case changed:
			return changes
		}
		return ignores
	}
	for _, tt := range []struct {
		name   string
		change func(*House) (bool, error)
		want   map[HouseStatus]string
	}{
		{"代金を確保", func(h *House) (bool, error) { return h.FundsHeld(Day, Calendar{Rate: 24}) },
			map[HouseStatus]string{HousePending: changes, HouseBuilding: ignores, HouseCompleted: ignores, HouseRemoved: ignores}},
		{"支払い", (*House).Pay, map[HouseStatus]string{HouseBuilding: changes, HouseCompleted: changes, HouseRemoved: changes}},
		{"取り消し", func(h *House) (bool, error) { return h.Cancel("insufficient_funds") }, map[HouseStatus]string{HousePending: changes, HouseCancelled: ignores}},
	} {
		for _, status := range []HouseStatus{HousePending, HouseBuilding, HouseCompleted, HouseCancelled, HouseRemoved} {
			h := House{Status: status}
			if got := outcome(tt.change(&h)); got != tt.want[status] {
				t.Errorf("%s from %s: %q, want %q", tt.name, status, got, tt.want[status])
			}
		}
	}
	for _, tt := range []struct {
		name   string
		change func(*Payment) (bool, error)
		want   map[PaymentStatus]string
	}{
		{"確保", (*Payment).FundsHeld, map[PaymentStatus]string{PaymentPending: changes, PaymentPaying: ignores, PaymentPaid: ignores}},
		{"支払い", (*Payment).Settle, map[PaymentStatus]string{PaymentPaying: changes, PaymentPaid: ignores}},
		{"不足", (*Payment).Reject, map[PaymentStatus]string{PaymentPending: changes, PaymentRejected: ignores}},
	} {
		for _, status := range []PaymentStatus{PaymentPending, PaymentPaying, PaymentPaid, PaymentRejected} {
			p := Payment{Status: status}
			if got := outcome(tt.change(&p)); got != tt.want[status] {
				t.Errorf("%s from %s: %q, want %q", tt.name, status, got, tt.want[status])
			}
		}
	}
}

func TestOccupied(t *testing.T) {
	for population, want := range map[int64]int64{0: 0, 14: 0, 15: 1, 20: 1, 29: 1, 30: 2, 50: 3, 150: 10, 400: 26} {
		if got := (Rent{Population: population}).Occupied(); got != want {
			t.Errorf("%d residents live in %d houses, want %d", population, got, want)
		}
	}
	if start := (Rent{Date: 3}).Start(); start != 3*Day {
		t.Errorf("start = %d", start)
	}
}
