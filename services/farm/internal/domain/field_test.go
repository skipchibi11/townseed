package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	epoch := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calendar := Calendar{Epoch: epoch, Rate: 24}
	tests := []struct {
		name string
		now  time.Time
		want GameTime
	}{
		{"現実の1時間はゲーム内の1日", epoch.Add(time.Hour), Day},
		{"ログアウト中や停止中も進む", epoch.Add(30 * 24 * time.Hour), 720 * Day},
		{"タイムゾーンに左右されない", epoch.Add(time.Hour).In(time.FixedZone("JST", 9*3600)), Day},
		{"起点より前は0", epoch.Add(-time.Hour), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := calendar.At(tt.now); got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestPlantingLifecycle(t *testing.T) {
	wheat, err := FindCrop("wheat")
	if err != nil {
		t.Fatal(err)
	}
	field := Field{Cultivator: "alice"}

	if err := field.RequestPlanting("bob", "p1", wheat); !errors.Is(err, ErrNotCultivator) {
		t.Fatalf("planting by another player: %v", err)
	}
	if err := field.RequestPlanting("alice", "p1", wheat); err != nil {
		t.Fatal(err)
	}
	if err := field.RequestPlanting("alice", "p2", wheat); !errors.Is(err, ErrFieldOccupied) {
		t.Fatalf("second planting: %v", err)
	}
	if _, err := field.Harvest("alice", 100*Day); !errors.Is(err, ErrNotMature) {
		t.Fatalf("harvest while awaiting seed: %v", err)
	}
	if err := field.Current.ConfirmSeed(Day, Calendar{Rate: 24}); err != nil {
		t.Fatal(err)
	}
	// 遅れて届いた結果で、成長中の栽培を変えない
	field.Current.RejectSeed()
	if err := field.Current.ConfirmSeed(3*Day, Calendar{Rate: 24}); err != nil || field.Current.MaturesAt != 4*Day {
		t.Fatalf("late confirmation: %+v, %v", field.Current, err)
	}
	if _, err := field.Harvest("alice", 4*Day-1); !errors.Is(err, ErrNotMature) {
		t.Fatalf("harvest one second early: %v", err)
	}
	if _, err := field.Harvest("bob", 4*Day); !errors.Is(err, ErrNotCultivator) {
		t.Fatalf("harvest by another player: %v", err)
	}
	if crop, err := field.Harvest("alice", 4*Day); err != nil || crop != wheat {
		t.Fatalf("got %+v, %v", crop, err)
	}
	if _, err := field.Harvest("alice", 4*Day); !errors.Is(err, ErrNotMature) {
		t.Fatalf("second harvest: %v", err)
	}
}

func TestCropsCanBeReplanted(t *testing.T) {
	for _, crop := range Crops() {
		if crop.Seeds < 1 || crop.Produce < 1 || crop.GrowthDays < 1 || crop.GrowthDays > 4 {
			t.Errorf("%+v breaks the agreed rules", crop)
		}
	}
}

func TestWorkIsShortenedToTheLimit(t *testing.T) {
	limited := Calendar{Rate: 24, MaxWorkSeconds: 60}
	for _, crop := range Crops() {
		p := Planting{Crop: crop.ID, Status: AwaitingSeed}
		if err := p.ConfirmSeed(Day, limited); err != nil || p.MaturesAt != Day+60*24 {
			t.Errorf("%s: %+v, %v", crop.ID, p, err)
		}
	}
	// 上限より短いものは延ばさない
	if got := limited.Work(100); got != 100 {
		t.Errorf("got %d", got)
	}
}
