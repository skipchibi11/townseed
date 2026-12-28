package domain

import "testing"

func TestLandscapeFor(t *testing.T) {
	for population, want := range map[int64]Landscape{
		0: {1, 50}, 20: {1, 50}, 49: {1, 50},
		50: {2, 150}, 149: {2, 150},
		150: {3, 400}, 399: {3, 400},
		400: {4, 0}, 100_000: {4, 0},
	} {
		if got := LandscapeFor(population); got != want {
			t.Errorf("%d residents: got %+v, want %+v", population, got, want)
		}
	}
}
