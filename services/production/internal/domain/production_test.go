package domain

import (
	"errors"
	"slices"
	"testing"
)

func TestRecipes(t *testing.T) {
	soup, err := FindRecipe("vegetable_soup")
	if err != nil || !slices.Equal(soup.Materials(4), []Ingredient{{"potato", 12}, {"carrot", 12}}) {
		t.Fatalf("got %v, %v", soup.Materials(4), err)
	}
	if again, _ := FindRecipe("vegetable_soup"); again.Ingredients[0].Quantity != 3 {
		t.Fatal("Materials changed the recipe")
	}
	if _, err := FindRecipe("gold"); !errors.Is(err, ErrUnknownRecipe) {
		t.Fatalf("got %v", err)
	}
	for _, r := range Recipes() {
		if len(r.Ingredients) == 0 || r.Output < 1 || r.Duration < 1 {
			t.Errorf("recipe is invalid: %+v", r)
		}
	}
}

func TestInstallWorkshop(t *testing.T) {
	for _, tt := range []struct {
		name   string
		parcel Parcel
		want   error
	}{
		{"自分の商工業地", Parcel{ID: "p", Owner: "alice", Business: true}, nil},
		{"自分の農地", Parcel{ID: "p", Owner: "alice"}, ErrNotBusiness},
		{"ほかのプレイヤーの商工業地", Parcel{ID: "p", Owner: "bob", Business: true}, ErrNotOwner},
	} {
		w, err := tt.parcel.InstallWorkshop("w", "alice")
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", tt.name, err)
		}
		if err == nil && w != (Workshop{ID: "w", Parcel: "p", Owner: "alice", Price: 200, Status: WorkshopPending}) {
			t.Errorf("%s: %+v", tt.name, w)
		}
	}
}

// どの状態からも、決まった順にだけ進む。すでに済んだ結果の再送では変わらない。
func TestTransitions(t *testing.T) {
	const changes, ignores = "changes", "ignores"
	outcome := func(changed bool, err error) string {
		switch {
		case err != nil && !errors.Is(err, ErrInvalidTransition):
			return err.Error()
		case err != nil:
			return ""
		case changed:
			return changes
		}
		return ignores
	}
	for _, tt := range []struct {
		name   string
		change func(*Workshop) (bool, error)
		want   map[WorkshopStatus]string
	}{
		{"代金を確保", (*Workshop).FundsHeld, map[WorkshopStatus]string{WorkshopPending: changes, WorkshopPaying: ignores, WorkshopReady: ignores}},
		{"支払い", (*Workshop).Paid, map[WorkshopStatus]string{WorkshopPaying: changes, WorkshopReady: ignores}},
		{"取り消し", func(w *Workshop) (bool, error) { return w.Cancel("insufficient_funds") }, map[WorkshopStatus]string{WorkshopPending: changes, WorkshopCancelled: ignores}},
	} {
		for _, status := range []WorkshopStatus{WorkshopPending, WorkshopPaying, WorkshopReady, WorkshopCancelled} {
			w := Workshop{Status: status}
			if got := outcome(tt.change(&w)); got != tt.want[status] || (got != changes && w.Status != status) {
				t.Errorf("%s from %s: %q, want %q", tt.name, status, got, tt.want[status])
			}
		}
	}
	for _, tt := range []struct {
		name   string
		change func(*Run) (bool, error)
		want   map[RunStatus]string
	}{
		{"材料を出庫", func(r *Run) (bool, error) { return r.MaterialsIssued(Day, Calendar{Rate: 24}) },
			map[RunStatus]string{RunAwaitingMaterials: changes, RunInProgress: ignores, RunStoring: ignores, RunCompleted: ignores}},
		{"材料なし", func(r *Run) (bool, error) { return r.Reject("insufficient_stock") },
			map[RunStatus]string{RunAwaitingMaterials: changes, RunRejected: ignores}},
		{"入庫", (*Run).Stored, map[RunStatus]string{RunStoring: changes, RunCompleted: ignores}},
	} {
		for _, status := range []RunStatus{RunAwaitingMaterials, RunInProgress, RunStoring, RunCompleted, RunRejected} {
			r := Run{Recipe: "flour", Batches: 1, Status: status}
			if got := outcome(tt.change(&r)); got != tt.want[status] || (got != changes && r.Status != status) {
				t.Errorf("%s from %s: %q, want %q", tt.name, status, got, tt.want[status])
			}
		}
	}
}

func TestRun(t *testing.T) {
	jam, err := FindRecipe("strawberry_jam")
	if err != nil {
		t.Fatal(err)
	}
	workshop := Workshop{ID: "w", Owner: "alice", Status: WorkshopPaying}
	for _, tt := range []struct {
		player  PlayerID
		status  WorkshopStatus
		batches int64
		want    error
	}{
		{"bob", WorkshopReady, 1, ErrNotOwner},
		{"alice", WorkshopPending, 1, ErrWorkshopNotReady},
		{"alice", WorkshopCancelled, 1, ErrWorkshopNotReady},
		{"alice", WorkshopReady, 0, ErrInvalidBatches},
		{"alice", WorkshopReady, 11, ErrInvalidBatches},
		{"alice", WorkshopReady, 10, nil},
	} {
		if _, err := (Workshop{Owner: "alice", Status: tt.status}).StartRun("r", tt.player, jam, tt.batches); !errors.Is(err, tt.want) {
			t.Errorf("%+v: %v", tt, err)
		}
	}

	// 1回1日を3回分で3日。完成は3個×3回
	run, err := workshop.StartRun("r", "alice", jam, 3)
	if err != nil || run.Output != 9 || run.Status != RunAwaitingMaterials {
		t.Fatalf("got %+v, %v", run, err)
	}
	if err := run.Finish(100 * Day); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("finished without materials: %v", err)
	}
	if _, err := run.MaterialsIssued(5*Day, Calendar{Rate: 24}); err != nil || run.CompletesAt != 8*Day {
		t.Fatalf("got %+v, %v", run, err)
	}
	if err := run.Finish(8*Day - 1); !errors.Is(err, ErrInvalidTransition) || run.Status != RunInProgress {
		t.Fatalf("finished one second early: %v", err)
	}
	if err := run.Finish(8 * Day); err != nil || run.Status != RunStoring {
		t.Fatalf("got %+v, %v", run, err)
	}
}

func TestRunIsShortenedToTheLimit(t *testing.T) {
	run := Run{Recipe: "strawberry_jam", Batches: 10, Status: RunAwaitingMaterials}
	if _, err := run.MaterialsIssued(Day, Calendar{Rate: 24, MaxWorkSeconds: 60}); err != nil || run.CompletesAt != Day+60*24 {
		t.Fatalf("got %+v, %v", run, err)
	}
}
