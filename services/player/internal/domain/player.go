// Package domain はプレイヤーの規則を表す。
package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidDisplayName = errors.New("display name is invalid")
	ErrTownFull           = errors.New("town is full")
)

const maxDisplayNameLength = 20

// PlayerID はIdPが発行した利用者IDと同じ値。
type PlayerID string

type Player struct {
	ID          PlayerID
	DisplayName string
	CreatedAt   time.Time
}

// NewPlayer は、表示名の前後の空白を除いて1〜20文字であることを確認する。
func NewPlayer(id PlayerID, displayName string, now time.Time) (Player, error) {
	name := strings.TrimSpace(displayName)
	length := utf8.RuneCountInString(name)
	if !utf8.ValidString(name) || length == 0 || length > maxDisplayNameLength || strings.ContainsFunc(name, isNotPrintable) {
		return Player{}, ErrInvalidDisplayName
	}
	return Player{ID: id, DisplayName: name, CreatedAt: now}, nil
}

func isNotPrintable(r rune) bool { return !unicode.IsPrint(r) }
