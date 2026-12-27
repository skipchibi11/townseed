package domain

import "errors"

var (
	ErrInvalidReservation      = errors.New("reservation is invalid")
	ErrInvalidTransfer         = errors.New("transfer is invalid")
	ErrInvalidTransition       = errors.New("reservation cannot change to the requested status")
	ErrInsufficientReservation = errors.New("reservation is insufficient")
)

type (
	ReservationID string
	TransferID    string
)

type ReservationStatus string

const (
	ReservationPlaced   ReservationStatus = "placed"
	ReservationRejected ReservationStatus = "rejected"
	ReservationReleased ReservationStatus = "released"
)

type RejectReason string

const (
	RejectInsufficientStock       RejectReason = "insufficient_stock"
	RejectUnknownItem             RejectReason = "unknown_item"
	RejectInsufficientReservation RejectReason = "insufficient_reservation"
)

// ReservationTerms は引当の条件。同じIDの依頼が再送されたものかを、値の比較で判定する。
type ReservationTerms struct {
	ID       ReservationID
	Owner    PlayerID
	Item     ItemID
	Quantity int64
}

// Reservation は、用途の決まった在庫。Remainingは、まだ移転も出庫も解除もしていない数。
type Reservation struct {
	ReservationTerms
	Remaining    int64
	Status       ReservationStatus
	RejectReason RejectReason
}

// NewReservation は、条件を確かめて引当を作る。
func NewReservation(terms ReservationTerms) (Reservation, error) {
	if terms.ID == "" || terms.Owner == "" || terms.Item == "" || terms.Quantity < 1 {
		return Reservation{}, ErrInvalidReservation
	}
	return Reservation{ReservationTerms: terms, Remaining: terms.Quantity, Status: ReservationPlaced}, nil
}

// Reject は、引き当てられなかったことを記録する。
func (r *Reservation) Reject(reason RejectReason) {
	r.Remaining, r.Status, r.RejectReason = 0, ReservationRejected, reason
}

// Reserve は使える在庫を引き当てる。足りなければ何も変えない。
func (s *Stock) Reserve(quantity int64) error {
	if quantity < 1 {
		return ErrInvalidQuantity
	}
	if s.Available() < quantity {
		return ErrInsufficientStock
	}
	s.Reserved += quantity
	return nil
}

// Release は残りをすべて在庫に戻す。すでに解除済みならfalseを返す。
func (r *Reservation) Release(stock *Stock) (bool, error) {
	switch {
	case r.Status == ReservationReleased:
		return false, nil
	case r.Status != ReservationPlaced:
		return false, ErrInvalidTransition
	case !r.holds(*stock) || stock.Reserved < r.Remaining:
		return false, ErrInvalidReservation
	}
	stock.Reserved -= r.Remaining
	r.Remaining, r.Status = 0, ReservationReleased
	return true, nil
}

func (r Reservation) holds(stock Stock) bool { return r.Owner == stock.Owner && r.Item == stock.Item }

// Transfer は、引当済みの在庫をほかのプレイヤーへ移すこと。Completedがfalseなら断ったことを表す。
type Transfer struct {
	ID          TransferID
	Reservation ReservationID
	Recipient   PlayerID
	Quantity    int64
	Completed   bool
}

// CheckTransfer は、移転できるだけの残りがあるかを確かめる。
func (r Reservation) CheckTransfer(recipient PlayerID, quantity int64) error {
	if recipient == "" || recipient == r.Owner || quantity < 1 {
		return ErrInvalidTransfer
	}
	if r.Remaining < quantity { // 断ったか解除した引当の残りは0
		return ErrInsufficientReservation
	}
	return nil
}

// Transfer は、引当済みの在庫をfromからtoへ移す。
func (r *Reservation) Transfer(from, to *Stock, quantity int64) error {
	if err := r.CheckTransfer(to.Owner, quantity); err != nil {
		return err
	}
	if !r.holds(*from) || to.Item != r.Item || from.Reserved < quantity || from.OnHand < quantity {
		return ErrInvalidTransfer
	}
	if err := to.Receive(quantity); err != nil {
		return err
	}
	from.OnHand -= quantity
	from.Reserved -= quantity
	r.Remaining -= quantity
	return nil
}

// ReservedIssue は、引当済みの在庫を減らすこと。
type ReservedIssue struct {
	ID          IssueID
	Reservation ReservationID
	Quantity    int64
}

// NewReservedIssue は、条件を確かめて出庫を作る。
func NewReservedIssue(id IssueID, reservation ReservationID, quantity int64) (ReservedIssue, error) {
	if id == "" || reservation == "" || quantity < 1 {
		return ReservedIssue{}, ErrInvalidIssue
	}
	return ReservedIssue{id, reservation, quantity}, nil
}

// Issue は、引当済みの在庫を減らす。
func (r *Reservation) Issue(stock *Stock, quantity int64) error {
	switch {
	case quantity < 1:
		return ErrInvalidIssue
	case r.Remaining < quantity: // 断ったか解除した引当の残りは0
		return ErrInsufficientReservation
	case !r.holds(*stock) || stock.Reserved < quantity || stock.OnHand < quantity:
		return ErrInvalidReservation
	}
	stock.OnHand -= quantity
	stock.Reserved -= quantity
	r.Remaining -= quantity
	return nil
}
