package domain

import (
	"errors"
	"testing"
)

func TestGrantTo(t *testing.T) {
	tests := []struct {
		name   string
		parcel Parcel
		want   error
	}{
		{"空いている初期区画", Parcel{Terrain: Plain, Starter: true}, nil},
		{"所有者がいる", Parcel{Terrain: Plain, Starter: true, Owner: "bob"}, ErrParcelOwned},
		{"水辺", Parcel{Terrain: Water}, ErrNotGrantable},
		{"販売用", Parcel{Terrain: Plain}, ErrNotGrantable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := tt.parcel
			err := tt.parcel.GrantTo("alice")
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if err != nil && tt.parcel != before {
				t.Fatal("failed grant changed the parcel")
			}
			if err == nil && (tt.parcel.Owner != "alice" || tt.parcel.Use != Farmland || tt.parcel.Version != 1) {
				t.Fatalf("got %+v", tt.parcel)
			}
		})
	}
}
