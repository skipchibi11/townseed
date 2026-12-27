package domain

import "errors"

var ErrSaleNotFound = errors.New("sale is not found")

type (
	SaleID     string
	SaleStatus string
)

const (
	SaleIssuing   SaleStatus = "issuing"   // 商品の出庫待ち
	SalePaying    SaleStatus = "paying"    // 代金の受け取り待ち
	SaleCompleted SaleStatus = "completed" // 代金を受け取った
)

// Sale は、1つの棚から街の客に売れた商品と、その代金。停止中に過ぎた日の分は1件にまとめる。
type Sale struct {
	ID       SaleID
	Display  DisplayID
	Player   PlayerID // 代金を受け取る店主
	Quantity int64
	Total    Money
	Date     int64 // 売れた、ゲーム内の日付
	Status   SaleStatus
}

// Issued は、商品を出庫できたことを記録する。
func (s *Sale) Issued() (bool, error) {
	return advance(&s.Status, SaleIssuing, SalePaying, SaleCompleted)
}

// Paid は、代金を受け取ったことを記録する。
func (s *Sale) Paid() (bool, error) { return advance(&s.Status, SalePaying, SaleCompleted) }
