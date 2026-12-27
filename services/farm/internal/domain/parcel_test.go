package domain

import (
	"errors"
	"testing"
)

func TestCheckField(t *testing.T) {
	for _, tt := range []struct {
		name   string
		parcel Parcel
		want   error
	}{
		{"自分の農地", Parcel{Cultivator: "alice", Arable: true}, nil},
		{"自分の商工業地", Parcel{Cultivator: "alice"}, ErrNotFarmland},
		{"ほかのプレイヤーの農地", Parcel{Cultivator: "bob", Arable: true}, ErrNotCultivator},
		{"ほかのプレイヤーの商工業地", Parcel{Cultivator: "bob"}, ErrNotCultivator},
	} {
		if err := tt.parcel.CheckField("alice"); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}
