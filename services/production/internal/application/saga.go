package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/townseed/townseed/services/production/internal/domain"
)

// 加工場のIDを代金の確保のIDに、製造のIDを材料の出庫と完成品の入庫のIDに使う。

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	OwnerID  domain.PlayerID `json:"ownerId"`
	Use      string          `json:"use"`
	Version  int64           `json:"version"`
}

type payeeData struct {
	Kind string `json:"kind"`
}

type holdRequestedData struct {
	HoldID  domain.WorkshopID `json:"holdId"`
	PayerID domain.PlayerID   `json:"payerId"`
	Payee   payeeData         `json:"payee"`
	Amount  domain.Money      `json:"amount"`
	Purpose string            `json:"purpose"`
}

type holdData struct {
	HoldID domain.WorkshopID `json:"holdId"`
}

type holdRejectedData struct {
	HoldID domain.WorkshopID `json:"holdId"`
	Reason string            `json:"reason"`
}

type issueLineData struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type issueRequestedData struct {
	IssueID domain.RunID    `json:"issueId"`
	OwnerID domain.PlayerID `json:"ownerId"`
	Lines   []issueLineData `json:"lines"`
}

type issueData struct {
	IssueID domain.RunID `json:"issueId"`
}

type issueRejectedData struct {
	IssueID domain.RunID `json:"issueId"`
	Reason  string       `json:"reason"`
}

type receiptRequestedData struct {
	ReceiptID domain.RunID    `json:"receiptId"`
	OwnerID   domain.PlayerID `json:"ownerId"`
	Item      domain.ItemID   `json:"item"`
	Quantity  int64           `json:"quantity"`
}

type receiptData struct {
	ReceiptID domain.RunID `json:"receiptId"`
}

// HandleEvent は、区画の所有者の変更と、依頼の結果を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error {
			if data.OwnerID == "" {
				return errors.New("ownerId is empty")
			}
			return tx.SaveParcel(ctx, domain.Parcel{ID: data.ParcelID, Owner: data.OwnerID, Business: data.Use == "business"}, data.Version)
		})
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateWorkshop(ctx, tx, data.HoldID, (*domain.Workshop).FundsHeld)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			return s.updateWorkshop(ctx, tx, data.HoldID, func(w *domain.Workshop) (bool, error) { return w.Cancel(data.Reason) })
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateWorkshop(ctx, tx, data.HoldID, (*domain.Workshop).Paid)
		})
	case "inventory.issue_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data issueData) error {
			return s.updateRun(ctx, tx, data.IssueID, func(r *domain.Run) (bool, error) { return r.MaterialsIssued(s.calendar.At(s.now())) })
		})
	case "inventory.issue_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data issueRejectedData) error {
			return s.updateRun(ctx, tx, data.IssueID, func(r *domain.Run) (bool, error) { return r.Reject(data.Reason) })
		})
	case "inventory.receipt_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data receiptData) error {
			return s.updateRun(ctx, tx, data.ReceiptID, (*domain.Run).Stored)
		})
	}
	return nil
}

// handle は、未処理のイベントだけをfnに渡し、処理済みの記録と結果を同時に確定する。
func handle[T any](ctx context.Context, s *Service, event InboundEvent, fn func(Tx, T) error) error {
	var data T
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx Tx) error {
		if first, err := tx.MarkProcessed(ctx, event.ID); err != nil || !first {
			return err
		}
		return fn(tx, data)
	})
}

// updateWorkshop は加工場の設置を進める。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateWorkshop(ctx context.Context, tx Tx, id domain.WorkshopID, change func(*domain.Workshop) (bool, error)) error {
	workshop, err := tx.LockWorkshop(ctx, id)
	if errors.Is(err, domain.ErrWorkshopNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	changed, err := change(&workshop)
	if err != nil {
		return fmt.Errorf("workshop %s is %s: %w", id, workshop.Status, err)
	}
	if !changed {
		return nil
	}
	if err := tx.SaveWorkshop(ctx, workshop, s.now()); err != nil {
		return err
	}
	if err := s.requestForWorkshop(ctx, tx, workshop); err != nil || workshop.Status != domain.WorkshopPaying {
		return err
	}
	return s.announceWorkshop(ctx, tx, id) // 使えるようになった
}

// updateRun は製造を進める。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateRun(ctx context.Context, tx Tx, id domain.RunID, change func(*domain.Run) (bool, error)) error {
	run, err := tx.LockRun(ctx, id)
	if errors.Is(err, domain.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	changed, err := change(&run)
	if err != nil {
		return fmt.Errorf("run %s is %s: %w", id, run.Status, err)
	}
	if !changed {
		return nil
	}
	if err := s.saveAndRequestRun(ctx, tx, run); err != nil || run.Status == domain.RunRejected {
		return err
	}
	return s.announceWorkshop(ctx, tx, run.Workshop)
}

// announceWorkshop は、全員の地図に見せる加工場の様子を知らせる。
// 製造、加工場の順にロックするため、トランザクションの最後に呼ぶ。
func (s *Service) announceWorkshop(ctx context.Context, tx Tx, id domain.WorkshopID) error {
	view, err := tx.RefreshWorkshopView(ctx, id)
	if err != nil {
		return err
	}
	return s.request(ctx, tx, "production.workshop_updated.v1", string(id), view)
}

func (s *Service) saveAndRequestRun(ctx context.Context, tx Tx, run domain.Run) error {
	if err := tx.SaveRun(ctx, run, s.now()); err != nil {
		return err
	}
	return s.requestForRun(ctx, tx, run)
}

// requestForWorkshop は、設置の状態に応じた依頼をWalletに送る。依頼することがなければ何もしない。
func (s *Service) requestForWorkshop(ctx context.Context, tx Tx, w domain.Workshop) error {
	switch w.Status {
	case domain.WorkshopPending:
		return s.request(ctx, tx, "wallet.hold_requested.v1", string(w.ID),
			holdRequestedData{w.ID, w.Owner, payeeData{"operator"}, w.Price, "workshop_installation"})
	case domain.WorkshopPaying:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", string(w.ID), holdData{w.ID})
	}
	return nil
}

// requestForRun は、製造の状態に応じた依頼をInventoryに送る。依頼することがなければ何もしない。
func (s *Service) requestForRun(ctx context.Context, tx Tx, r domain.Run) error {
	switch r.Status {
	case domain.RunAwaitingMaterials:
		recipe, err := domain.FindRecipe(r.Recipe)
		if err != nil {
			return err
		}
		var lines []issueLineData
		for _, material := range recipe.Materials(r.Batches) {
			lines = append(lines, issueLineData(material))
		}
		return s.request(ctx, tx, "inventory.issue_requested.v1", string(r.ID), issueRequestedData{r.ID, r.Player, lines})
	case domain.RunStoring:
		return s.request(ctx, tx, "inventory.receipt_requested.v1", string(r.ID), receiptRequestedData{r.ID, r.Player, r.Recipe, r.Output})
	}
	return nil
}

func (s *Service) request(ctx context.Context, tx Tx, eventType, aggregateID string, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
}
