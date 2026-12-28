package domain

// Parcel は、Landの区画のうち栽培に関わる部分の複製。
type Parcel struct {
	ID         ParcelID
	Cultivator PlayerID
	Arable     bool   // 農地か
	Transfer   string // 区画を止めている売買のID。止めていなければ空
	Version    int64
}

// CheckField は、プレイヤーがこの区画に畑を作れるかを確かめる。
func (p Parcel) CheckField(player PlayerID) error {
	if p.Cultivator != player {
		return ErrNotCultivator
	}
	if !p.Arable {
		return ErrNotFarmland
	}
	if p.Transfer != "" {
		return ErrInTransfer
	}
	return nil
}
