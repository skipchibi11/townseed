// Package application はWalletサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/townseed/townseed/services/wallet/internal/domain"
)

var ErrAccountNotFound = errors.New("account is not found")

// TransactionPageSize は、取引履歴を1回に返す最大件数。
const TransactionPageSize = 50

const reasonStarterFunds = "starter_funds"

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// GetAccount は、口座がなければErrAccountNotFoundを返す。
	GetAccount(ctx context.Context, player domain.PlayerID) (domain.Account, error)
	// ListTransactions は、beforeより古い取引を新しい順に返す。beforeが0なら最新から返す。
	ListTransactions(ctx context.Context, player domain.PlayerID, before int64, limit int) ([]Transaction, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// AddPlayerAccount は、口座がすでにあればfalseを返す。
	AddPlayerAccount(ctx context.Context, player domain.PlayerID) (bool, error)
	// LockAccounts は、見つかった口座をデッドロックしない順でロックして返す。
	LockAccounts(ctx context.Context, owners ...domain.Owner) (map[domain.Owner]*domain.Account, error)
	SaveAccount(ctx context.Context, account domain.Account) error
	AppendEntry(ctx context.Context, entry LedgerEntry) error
	// LockHold は、確保がなければfalseを返す。
	LockHold(ctx context.Context, id domain.HoldID) (domain.Hold, bool, error)
	AddHold(ctx context.Context, hold domain.Hold) error
	SaveHoldStatus(ctx context.Context, hold domain.Hold) error
	// FindPayout は、支払いがなければfalseを返す。
	FindPayout(ctx context.Context, id domain.PayoutID) (domain.Payout, bool, error)
	AddPayout(ctx context.Context, payout domain.Payout) error
	// FindAllowance は、発行と、実際に発行した金額を返す。なければfalseを返す。
	FindAllowance(ctx context.Context, id domain.AllowanceID) (domain.Allowance, domain.Money, bool, error)
	AddAllowance(ctx context.Context, allowance domain.Allowance, issued domain.Money) error
	AppendEvent(ctx context.Context, event Event) error
}

// LedgerEntry は台帳の1行。HoldID、PayoutID、AllowanceIDは、それによらない移動なら空になる。
type LedgerEntry struct {
	From, To    int64
	Amount      domain.Money
	Reason      string
	HoldID      domain.HoldID
	PayoutID    domain.PayoutID
	AllowanceID domain.AllowanceID
	EventID     string
	OccurredAt  time.Time
}

// Transaction は、あるプレイヤーから見た通貨の移動。Amountは受け取りなら正、支払いなら負。
type Transaction struct {
	ID         int64
	Amount     domain.Money
	Reason     string
	OccurredAt time.Time
}

type Service struct {
	store        Store
	now          Clock
	starterFunds domain.Money
}

// NewService は、登録したプレイヤーにstarterFundsを発行するServiceを返す。
func NewService(store Store, now Clock, starterFunds domain.Money) *Service {
	return &Service{store, now, starterFunds}
}

func (s *Service) GetAccount(ctx context.Context, player domain.PlayerID) (domain.Account, error) {
	return s.store.GetAccount(ctx, player)
}

// ListTransactions は取引履歴と、続きを得るためのIDを返す。続きがなければ0を返す。
func (s *Service) ListTransactions(ctx context.Context, player domain.PlayerID, before int64) ([]Transaction, int64, error) {
	transactions, err := s.store.ListTransactions(ctx, player, before, TransactionPageSize+1)
	if err != nil || len(transactions) <= TransactionPageSize {
		return transactions, 0, err
	}
	transactions = transactions[:TransactionPageSize]
	return transactions, transactions[TransactionPageSize-1].ID, nil
}

type registeredData struct {
	PlayerID domain.PlayerID `json:"playerId"`
}

// ownerData は、口座の持ち主。プレイヤーでなければPlayerIDは空になる。
type ownerData struct {
	Kind     domain.OwnerKind `json:"kind"`
	PlayerID domain.PlayerID  `json:"playerId,omitempty"`
}

type holdRequestedData struct {
	HoldID  domain.HoldID   `json:"holdId"`
	PayerID domain.PlayerID `json:"payerId,omitempty"`
	Payer   *ownerData      `json:"payer,omitempty"` // プレイヤー以外が支払うときだけ、PayerIDの代わりに使う
	Payee   ownerData       `json:"payee"`
	Amount  domain.Money    `json:"amount"`
	Tax     domain.Money    `json:"tax,omitempty"`
	Purpose string          `json:"purpose"`
}

type holdData struct {
	HoldID domain.HoldID `json:"holdId"`
}

type holdRejectedData struct {
	HoldID domain.HoldID       `json:"holdId"`
	Reason domain.RejectReason `json:"reason"`
}

// HandleEvent は他サービスのイベントと依頼を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "player.registered.v1":
		return handle(ctx, s, event, func(tx Tx, data registeredData) error {
			return s.openAccount(ctx, tx, event, data.PlayerID)
		})
	case "wallet.hold_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRequestedData) error {
			return s.placeHold(ctx, tx, data)
		})
	case "wallet.settlement_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.settle(ctx, tx, event, data.HoldID)
		})
	case "wallet.release_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.release(ctx, tx, data.HoldID)
		})
	case "wallet.payout_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data payoutRequestedData) error {
			return s.payOut(ctx, tx, event, data)
		})
	case "wallet.allowance_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data allowanceRequestedData) error {
			return s.issueAllowance(ctx, tx, event, data)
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

func (s *Service) openAccount(ctx context.Context, tx Tx, event InboundEvent, player domain.PlayerID) error {
	if player == "" {
		return errors.New("playerId is empty")
	}
	if first, err := tx.AddPlayerAccount(ctx, player); err != nil || !first {
		return err
	}
	operator, account, err := lockPair(ctx, tx, domain.Operator, domain.PlayerOwner(player))
	if err != nil {
		return err
	}
	if err := domain.Issue(operator, account, s.starterFunds); err != nil {
		return err
	}
	return s.saveTransfer(ctx, tx, operator, account, LedgerEntry{
		Amount: s.starterFunds, Reason: reasonStarterFunds, EventID: event.ID,
	})
}

func (s *Service) placeHold(ctx context.Context, tx Tx, data holdRequestedData) error {
	payer := domain.PlayerOwner(data.PayerID)
	if data.Payer != nil {
		if data.PayerID != "" || data.Payer.Kind == domain.OwnerPlayer {
			return domain.ErrInvalidHold
		}
		payer = domain.Owner{Kind: data.Payer.Kind, PlayerID: data.Payer.PlayerID}
	}
	hold, err := domain.NewHold(domain.HoldTerms{
		ID:      data.HoldID,
		Payer:   payer,
		Payee:   domain.Owner{Kind: data.Payee.Kind, PlayerID: data.Payee.PlayerID},
		Amount:  data.Amount,
		Tax:     data.Tax,
		Purpose: data.Purpose,
	})
	if err != nil {
		return err
	}
	existing, found, err := tx.LockHold(ctx, hold.ID)
	if err != nil {
		return err
	}
	if found {
		// 別のイベントとして再送された依頼には、最初の結果をもう一度知らせる
		if existing.HoldTerms != hold.HoldTerms {
			return fmt.Errorf("hold %s was requested with different terms", hold.ID)
		}
		return s.announcePlacement(ctx, tx, existing)
	}

	accounts, err := tx.LockAccounts(ctx, payer, hold.Payee)
	if err != nil {
		return err
	}
	if len(accounts) != 2 {
		hold.Reject(domain.RejectAccountNotFound)
	} else {
		switch err := accounts[payer].Hold(hold.Amount); {
		case errors.Is(err, domain.ErrInsufficientFunds):
			hold.Reject(domain.RejectInsufficientFunds)
		case err != nil:
			return err
		default:
			if err := tx.SaveAccount(ctx, *accounts[payer]); err != nil {
				return err
			}
		}
	}
	if err := tx.AddHold(ctx, hold); err != nil {
		return err
	}
	return s.announcePlacement(ctx, tx, hold)
}

// announcePlacement は、確保できたかどうかを知らせる。支払いや解除の後でも、確保できた事実は変わらない。
func (s *Service) announcePlacement(ctx context.Context, tx Tx, hold domain.Hold) error {
	if hold.Status == domain.HoldRejected {
		return s.announce(ctx, tx, "wallet.hold_rejected.v1", hold.ID, holdRejectedData{hold.ID, hold.RejectReason})
	}
	return s.announce(ctx, tx, "wallet.hold_placed.v1", hold.ID, holdData{hold.ID})
}

func (s *Service) settle(ctx context.Context, tx Tx, event InboundEvent, id domain.HoldID) error {
	hold, changed, err := finishHold(ctx, tx, id, domain.HoldSettled)
	if err != nil {
		return err
	}
	if changed {
		owners := []domain.Owner{hold.Payer, hold.Payee}
		if hold.Tax > 0 {
			owners = append(owners, domain.Operator)
		}
		accounts, err := lockAll(ctx, tx, owners...)
		if err != nil {
			return err
		}
		payer, payee := accounts[hold.Payer], accounts[hold.Payee]
		if err := domain.Settle(payer, payee, hold.Amount); err != nil {
			return err
		}
		if err := s.saveTransfer(ctx, tx, payer, payee, LedgerEntry{
			Amount: hold.Amount, Reason: hold.Purpose, HoldID: hold.ID, EventID: event.ID,
		}); err != nil {
			return err
		}
		if hold.Tax > 0 {
			operator := accounts[domain.Operator]
			if err := domain.Collect(payee, operator, hold.Tax); err != nil {
				return err
			}
			if err := s.saveTransfer(ctx, tx, payee, operator, LedgerEntry{
				Amount: hold.Tax, Reason: domain.SalesTaxReason, HoldID: hold.ID, EventID: event.ID,
			}); err != nil {
				return err
			}
		}
	}
	return s.announce(ctx, tx, "wallet.hold_settled.v1", hold.ID, holdData{hold.ID})
}

func (s *Service) release(ctx context.Context, tx Tx, id domain.HoldID) error {
	hold, changed, err := finishHold(ctx, tx, id, domain.HoldReleased)
	if err != nil {
		return err
	}
	if changed {
		accounts, err := tx.LockAccounts(ctx, hold.Payer)
		if err != nil {
			return err
		}
		payer := accounts[hold.Payer]
		if payer == nil {
			return ErrAccountNotFound
		}
		if err := payer.Release(hold.Amount); err != nil {
			return err
		}
		if err := tx.SaveAccount(ctx, *payer); err != nil {
			return err
		}
	}
	return s.announce(ctx, tx, "wallet.hold_released.v1", hold.ID, holdData{hold.ID})
}

// finishHold は確保を終える。すでに同じ状態で終わっていればfalseを返す。
func finishHold(ctx context.Context, tx Tx, id domain.HoldID, status domain.HoldStatus) (domain.Hold, bool, error) {
	hold, found, err := tx.LockHold(ctx, id)
	if err != nil {
		return hold, false, err
	}
	if !found {
		// 確保の依頼より先に届いた場合は、再配信で処理する
		return hold, false, fmt.Errorf("hold %s is not found", id)
	}
	changed, err := hold.Finish(status)
	if err != nil {
		return hold, false, fmt.Errorf("hold %s is %s: %w", id, hold.Status, err)
	}
	if changed {
		err = tx.SaveHoldStatus(ctx, hold)
	}
	return hold, changed, err
}

// lockAll は、互いに異なる持ち主の口座をすべてロックする。1つでもなければErrAccountNotFoundを返す。
func lockAll(ctx context.Context, tx Tx, owners ...domain.Owner) (map[domain.Owner]*domain.Account, error) {
	accounts, err := tx.LockAccounts(ctx, owners...)
	if err != nil {
		return nil, err
	}
	if len(accounts) != len(owners) {
		return nil, ErrAccountNotFound
	}
	return accounts, nil
}

func lockPair(ctx context.Context, tx Tx, first, second domain.Owner) (*domain.Account, *domain.Account, error) {
	accounts, err := lockAll(ctx, tx, first, second)
	return accounts[first], accounts[second], err
}

// saveTransfer は、2つの口座の残高と台帳を同時に保存する。
func (s *Service) saveTransfer(ctx context.Context, tx Tx, from, to *domain.Account, entry LedgerEntry) error {
	if err := tx.SaveAccount(ctx, *from); err != nil {
		return err
	}
	if err := tx.SaveAccount(ctx, *to); err != nil {
		return err
	}
	entry.From, entry.To, entry.OccurredAt = from.ID, to.ID, s.now()
	return tx.AppendEntry(ctx, entry)
}

func (s *Service) announce(ctx context.Context, tx Tx, eventType string, id domain.HoldID, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, string(id), data))
}
