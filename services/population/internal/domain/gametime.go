package domain

import "time"

// GameTime は、ゲーム内の起点から経過したゲーム内の秒数。
type GameTime int64

// Day はゲーム内の1日。
const Day GameTime = 24 * 60 * 60

const (
	hour GameTime = 60 * 60
	// HoursPerDay は、ゲーム内の1日の時間数。
	HoursPerDay = int64(Day / hour)
)

// Calendar は現実時刻をゲーム内時間に換算する。全サービスで同じ設定を使う。
type Calendar struct {
	Epoch time.Time // ゲーム内の起点に対応する現実時刻
	Rate  int64     // 現実の1秒で進むゲーム内の秒数
}

// At は現実時刻に対応するゲーム内時間を返す。起点より前は0とする。
func (c Calendar) At(now time.Time) GameTime {
	elapsed := now.Sub(c.Epoch)
	if elapsed < 0 {
		return 0
	}
	return GameTime(elapsed.Milliseconds() * c.Rate / 1000)
}

// Date は、ゲーム内の起点を0とした日付を返す。
func (t GameTime) Date() int64 { return int64(t / Day) }

// Hour は、その日のうちに過ぎた時間数（0〜23）を返す。
func (t GameTime) Hour() int64 { return int64(t % Day / hour) }
