package httpapi

import (
	"encoding/json"
	"net/http"
)

// decode はリクエスト本文を読み取る。失敗した場合は400を返してfalseになる。
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "リクエストの形式が正しくありません")
		return false
	}
	return true
}
