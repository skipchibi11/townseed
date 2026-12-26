package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewPlayer(t *testing.T) {
	tests := []struct {
		name, input, want string
		err               error
	}{
		{"前後の空白を除く", "  たね ", "たね", nil},
		{"20文字は使える", strings.Repeat("種", 20), strings.Repeat("種", 20), nil},
		{"21文字は使えない", strings.Repeat("種", 21), "", ErrInvalidDisplayName},
		{"空白だけは使えない", "   ", "", ErrInvalidDisplayName},
		{"制御文字は使えない", "a\nb", "", ErrInvalidDisplayName},
		{"見えない書式文字は使えない", "a\u202eb", "", ErrInvalidDisplayName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			player, err := NewPlayer("alice", tt.input, time.Now())
			if !errors.Is(err, tt.err) || player.DisplayName != tt.want {
				t.Fatalf("got %q, %v", player.DisplayName, err)
			}
		})
	}
}
