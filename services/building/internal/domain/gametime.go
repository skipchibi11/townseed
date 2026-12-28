package domain

import "time"

// GameTime は、ゲーム内の起点から経過したゲーム内の秒数。
type GameTime int64

// Day はゲーム内の1日。
const Day GameTime = 24 * 60 * 60

// Calendar は現実時刻をゲーム内時間に換算する。全サービスで同じ設定を使う。
type Calendar struct {
	Epoch time.Time // ゲーム内の起点に対応する現実時刻
	Rate  int64     // 現実の1秒で進むゲーム内の秒数

	// MaxWorkSeconds は、栽培、製造、建築にかかる現実の秒数の上限。0なら上限はない。動作確認を早く終えるために使う。
	MaxWorkSeconds int64
}

// MaxWork は、栽培、製造、建築にかかるゲーム内の秒数の上限を返す。0なら上限はない。
func (c Calendar) MaxWork() GameTime { return GameTime(c.MaxWorkSeconds * c.Rate) }

// Work は、栽培、製造、建築に実際にかかるゲーム内の秒数を返す。
func (c Calendar) Work(standard GameTime) GameTime {
	if limit := c.MaxWork(); limit > 0 {
		return min(standard, limit)
	}
	return standard
}

// At は現実時刻に対応するゲーム内時間を返す。起点より前は0とする。
func (c Calendar) At(now time.Time) GameTime {
	elapsed := now.Sub(c.Epoch)
	if elapsed < 0 {
		return 0
	}
	return GameTime(elapsed.Milliseconds() * c.Rate / 1000)
}
