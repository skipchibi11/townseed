package domain

const (
	// ResidentsPerHouse は、1軒に住む人数。
	ResidentsPerHouse = 15
	// DailyRent は、入居中の家1軒の、1日の家賃。
	DailyRent Money = 20
)

type (
	RentID    string
	PaymentID string
)

// Rent は、街全体の1日分の家賃。
type Rent struct {
	ID         RentID
	Date       int64
	Population int64
}

// Occupied は、人が住む家の数の上限を返す。端数の人は、家に住まない。
func (r Rent) Occupied() int64 { return max(0, r.Population) / ResidentsPerHouse }

// Start は、その日の始まりを返す。それまでに完成した家だけに、住民が住む。
func (r Rent) Start() GameTime { return GameTime(r.Date) * Day }

type PaymentStatus string

const (
	PaymentPending  PaymentStatus = "pending"  // 住民の代金の確保待ち
	PaymentPaying   PaymentStatus = "paying"   // 確保し、支払い待ち。もう取り消せない
	PaymentPaid     PaymentStatus = "paid"     // 支払い済み
	PaymentRejected PaymentStatus = "rejected" // 確保できなかった。その日は払わない
)

// Payment は、住民が1軒の家に払う、1日分の家賃。
type Payment struct {
	ID     PaymentID
	Rent   RentID
	House  HouseID
	Payee  PlayerID // 依頼を受けたときの所有者
	Amount Money
	Status PaymentStatus
}

func (p *Payment) FundsHeld() (bool, error) {
	return advance(&p.Status, PaymentPending, PaymentPaying, PaymentPaid)
}

func (p *Payment) Settle() (bool, error) { return advance(&p.Status, PaymentPaying, PaymentPaid) }

func (p *Payment) Reject() (bool, error) { return advance(&p.Status, PaymentPending, PaymentRejected) }
