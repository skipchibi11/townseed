package domain

import "errors"

var (
	ErrRunNotFound    = errors.New("run is not found")
	ErrWorkshopBusy   = errors.New("workshop is already running")
	ErrInvalidBatches = errors.New("number of batches is invalid")
)

// MaxBatches は、まとめて作れる回数の上限。
const MaxBatches = 10

type (
	RunID     string
	RunStatus string
)

const (
	RunAwaitingMaterials RunStatus = "awaiting_materials" // 材料の出庫待ち
	RunInProgress        RunStatus = "in_progress"        // 材料を使い、製造中
	RunStoring           RunStatus = "storing"            // 完成し、入庫待ち
	RunCompleted         RunStatus = "completed"          // 入庫済み
	RunRejected          RunStatus = "rejected"           // 材料がなく取り消した
)

// Run は、材料の出庫から完成品の入庫までの1回の製造。
type Run struct {
	ID           RunID
	Workshop     WorkshopID
	Player       PlayerID
	Recipe       ItemID
	Batches      int64
	Output       int64 // 完成数の合計。受け付けた後にレシピを変えても変わらない
	Status       RunStatus
	RejectReason string
	StartedAt    GameTime // 始まるまでは0
	CompletesAt  GameTime
}

// StartRun は、材料を待つ製造を受け付ける。
func (w Workshop) StartRun(id RunID, player PlayerID, recipe Recipe, batches int64) (Run, error) {
	if err := w.CheckUse(player); err != nil {
		return Run{}, err
	}
	if batches < 1 || batches > MaxBatches {
		return Run{}, ErrInvalidBatches
	}
	return Run{ID: id, Workshop: w.ID, Player: player, Recipe: recipe.Item, Batches: batches,
		Output: recipe.Output * batches, Status: RunAwaitingMaterials}, nil
}

// MaterialsIssued は、すべての材料を使えた製造を始める。
func (r *Run) MaterialsIssued(now GameTime, calendar Calendar) (bool, error) {
	recipe, err := FindRecipe(r.Recipe)
	if err != nil {
		return false, err
	}
	changed, err := advance(&r.Status, RunAwaitingMaterials, RunInProgress, RunStoring, RunCompleted)
	if changed {
		r.StartedAt = now
		r.CompletesAt = now + calendar.Work(recipe.Duration*GameTime(r.Batches))
	}
	return changed, err
}

// Reject は、材料を使えなかった製造を取り消す。
func (r *Run) Reject(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	changed, err := advance(&r.Status, RunAwaitingMaterials, RunRejected)
	if changed {
		r.RejectReason = reason
	}
	return changed, err
}

// Finish は、期限を過ぎた製造を完成させ、入庫を待つ状態にする。
func (r *Run) Finish(now GameTime) error {
	if r.Status != RunInProgress || now < r.CompletesAt {
		return ErrInvalidTransition
	}
	r.Status = RunStoring
	return nil
}

// Stored は、完成品を入庫できたことを記録する。
func (r *Run) Stored() (bool, error) { return advance(&r.Status, RunStoring, RunCompleted) }
