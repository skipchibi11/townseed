package domain

import (
	"errors"
	"slices"
	"strings"
)

var (
	ErrInvalidIssue   = errors.New("issue is invalid")
	ErrInvalidReceipt = errors.New("receipt is invalid")
)

type (
	IssueID   string
	ReceiptID string
)

type IssueLine struct {
	Item     ItemID
	Quantity int64
}

// Issue は、使える在庫をまとめて減らすこと。RejectReasonが空でなければ断ったことを表す。
type Issue struct {
	ID           IssueID
	Owner        PlayerID
	Lines        []IssueLine // 品目の順。同じ品目は1つだけ
	RejectReason RejectReason
}

// NewIssue は、条件を確かめて出庫を作る。
func NewIssue(id IssueID, owner PlayerID, lines []IssueLine) (Issue, error) {
	if id == "" || owner == "" || len(lines) == 0 {
		return Issue{}, ErrInvalidIssue
	}
	lines = slices.Clone(lines)
	slices.SortFunc(lines, func(a, b IssueLine) int { return strings.Compare(string(a.Item), string(b.Item)) })
	for i, line := range lines {
		if line.Item == "" || line.Quantity < 1 || (i > 0 && line.Item == lines[i-1].Item) {
			return Issue{}, ErrInvalidIssue
		}
	}
	return Issue{ID: id, Owner: owner, Lines: lines}, nil
}

// SameRequest は、同じ内容の依頼かを返す。結果は比べない。
func (i Issue) SameRequest(other Issue) bool {
	return i.ID == other.ID && i.Owner == other.Owner && slices.Equal(i.Lines, other.Lines)
}

// TakeFrom は、Linesと同じ順の在庫からまとめて出庫する。1つでも足りなければ、どの在庫も変えない。
func (i Issue) TakeFrom(stocks []Stock) error {
	if len(stocks) != len(i.Lines) {
		return ErrInvalidIssue
	}
	taken := slices.Clone(stocks)
	for n, line := range i.Lines {
		if taken[n].Owner != i.Owner || taken[n].Item != line.Item {
			return ErrInvalidIssue
		}
		if err := taken[n].Issue(line.Quantity); err != nil {
			return err
		}
	}
	copy(stocks, taken)
	return nil
}

// Receipt は、ほかのサービスで生まれた物を在庫に加えること。
type Receipt struct {
	ID       ReceiptID
	Owner    PlayerID
	Item     ItemID
	Quantity int64
}

// NewReceipt は、条件を確かめて入庫を作る。
func NewReceipt(id ReceiptID, owner PlayerID, item ItemID, quantity int64) (Receipt, error) {
	if id == "" || owner == "" || quantity < 1 {
		return Receipt{}, ErrInvalidReceipt
	}
	if !KnownItem(item) {
		return Receipt{}, ErrUnknownItem
	}
	return Receipt{id, owner, item, quantity}, nil
}
