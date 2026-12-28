package domain

import "errors"

var ErrSaleNotFound = errors.New("sale is not found")

type (
	SaleID string
	// PurchaseID は、住民の1回の買い物。複数の棚からの販売をまとめる。
	PurchaseID string
	SaleStatus string
)

const (
	SaleHolding   SaleStatus = "holding"   // 住民の代金の確保待ち
	SaleIssuing   SaleStatus = "issuing"   // 商品の出庫待ち。もう取り消せない
	SalePaying    SaleStatus = "paying"    // 支払い待ち
	SaleCompleted SaleStatus = "completed" // 代金を受け取った
	SaleCancelled SaleStatus = "cancelled" // 住民の残高が足りず、売れなかった
)

// SalesTaxPercent は、売り上げから運営が受け取る売上税の割合。
const SalesTaxPercent = 10

// salesTax は、販売の代金にかかる売上税を返す。端数は切り捨てる。桁あふれしないよう、100ごとに分けて計算する。
func salesTax(total Money) Money {
	return total/100*SalesTaxPercent + total%100*SalesTaxPercent/100
}

// Sale は、1つの棚から住民に売れた商品と、その代金。Taxは、代金のうち運営が受け取る売上税。
type Sale struct {
	ID       SaleID
	Purchase PurchaseID
	Display  DisplayID
	Player   PlayerID // 代金を受け取る店主
	Quantity int64
	Total    Money
	Tax      Money
	Date     int64 // 売れた、ゲーム内の日付
	Status   SaleStatus
}

// FundsHeld は、住民の代金を確保できたことを記録する。
func (s *Sale) FundsHeld() (bool, error) {
	return advance(&s.Status, SaleHolding, SaleIssuing, SalePaying, SaleCompleted)
}

// Cancel は、代金を確保できなかった販売を取り消す。
func (s *Sale) Cancel() (bool, error) { return advance(&s.Status, SaleHolding, SaleCancelled) }

// Issued は、商品を出庫できたことを記録する。
func (s *Sale) Issued() (bool, error) {
	return advance(&s.Status, SaleIssuing, SalePaying, SaleCompleted)
}

// Paid は、代金を受け取ったことを記録する。
func (s *Sale) Paid() (bool, error) { return advance(&s.Status, SalePaying, SaleCompleted) }
