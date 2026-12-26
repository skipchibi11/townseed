//go:build e2e

// Package e2e は、起動中の全サービスをHTTPとPub/Subだけで検証する。`make test-e2e` で実行する。
package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"
)

const (
	farm      = "http://127.0.0.1:18081"
	player    = "http://127.0.0.1:18082"
	land      = "http://127.0.0.1:18083"
	inventory = "http://127.0.0.1:18084"
	pubsub    = "http://127.0.0.1:18085/v1/projects/townseed-local"
	idp       = "http://127.0.0.1:18090"
)

type object = map[string]any

func request(t *testing.T, token, method, url string, body any, headers ...string) (int, object) {
	t.Helper()
	encoded, _ := json.Marshal(body)
	r, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var decoded object
	_ = json.Unmarshal(raw, &decoded)
	return response.StatusCode, decoded
}

func expect(t *testing.T, want int, token, method, url string, body any, headers ...string) object {
	t.Helper()
	code, response := request(t, token, method, url, body, headers...)
	if code != want {
		t.Fatalf("%s %s = %d %v, want %d", method, url, code, response, want)
	}
	return response
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func login(t *testing.T, name string) string {
	t.Helper()
	return expect(t, 200, "", "POST", idp+"/token", object{"name": name})["token"].(string)
}

func stocks(t *testing.T, token string) map[string]float64 {
	t.Helper()
	items := map[string]float64{}
	for _, s := range expect(t, 200, token, "GET", inventory+"/v1/stocks", nil)["stocks"].([]any) {
		items[s.(object)["item"].(string)] = s.(object)["onHand"].(float64)
	}
	return items
}

func planting(t *testing.T, token string) object {
	t.Helper()
	fields := expect(t, 200, token, "GET", farm+"/v1/fields", nil)["fields"].([]any)
	current, _ := fields[0].(object)["planting"].(object)
	return current
}

func publish(t *testing.T, topic, key string, event []byte) {
	t.Helper()
	expect(t, 200, "", "POST", pubsub+"/topics/"+topic+":publish", object{"messages": []object{{
		"data": base64.StdEncoding.EncodeToString(event), "orderingKey": key,
	}}})
}

// setUp は登録し、区画と種が届くのを待って畑を作る。
func setUp(t *testing.T, name string) (token, field string) {
	t.Helper()
	token = login(t, name)
	expect(t, 201, token, "POST", player+"/v1/players", object{"displayName": name})
	var parcel string
	eventually(t, "starter parcel", func() bool {
		for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
			if p.(object)["ownership"] == "mine" {
				parcel = p.(object)["id"].(string)
			}
		}
		return parcel != ""
	})
	eventually(t, "starter seeds", func() bool { return len(stocks(t, token)) == 5 })
	eventually(t, "field", func() bool {
		code, body := request(t, token, "POST", farm+"/v1/fields", object{"parcelId": parcel})
		field, _ = body["id"].(string)
		return code == 201
	})
	return token, field
}

func TestFromRegistrationToHarvest(t *testing.T) {
	t.Parallel()
	token, field := setUp(t, "alice-"+uuid.New().String()[:8])
	other := login(t, "mallory")
	plantings := farm + "/v1/fields/" + field + "/plantings"
	key := uuid.New().String()

	expect(t, 401, "", "GET", farm+"/v1/fields", nil)
	expect(t, 401, token+"x", "GET", farm+"/v1/fields", nil)
	expect(t, 403, other, "POST", plantings, object{"crop": "carrot"}, "Idempotency-Key", uuid.New().String())

	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if code, body := request(t, token, "POST", plantings, object{"crop": "carrot"}, "Idempotency-Key", key); code != 202 {
				t.Errorf("planting = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	eventually(t, "growing", func() bool { return planting(t, token)["status"] == "growing" })
	id := planting(t, token)["id"].(string)
	if n := stocks(t, token)["carrot_seed"]; n != 2 {
		t.Fatalf("seeds after planting = %v, want 2", n)
	}

	harvest := farm + "/v1/plantings/" + id + "/harvest"
	expect(t, 403, other, "POST", harvest, nil)
	eventually(t, "mature", func() bool { code, _ := request(t, token, "POST", harvest, nil); return code == 200 })
	for range 5 {
		wg.Go(func() { request(t, token, "POST", harvest, nil) })
	}
	wg.Wait()
	eventually(t, "harvest in stock", func() bool { return stocks(t, token)["carrot"] == 3 })
	// 二重に入庫される場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if s := stocks(t, token); s["carrot"] != 3 || s["carrot_seed"] != 3 {
		t.Fatalf("after harvest: %v", s)
	}
}

func TestDuplicateAndBrokenEvents(t *testing.T) {
	t.Parallel()
	name := "bob-" + uuid.New().String()[:8]
	token, field := setUp(t, name)
	event := fmt.Appendf(nil, `{"eventId":%q,"eventType":"farm.crop_harvested.v1","occurredAt":"2026-12-26T00:00:00Z","aggregateId":%q,"correlationId":%q,
		"data":{"plantingId":%q,"playerId":"dev-%s","crop":"wheat","produce":9,"seeds":1}}`, uuid.New(), field, uuid.New(), uuid.New(), name)

	// 処理できないイベントがあっても、別のキーのイベントは進む
	publish(t, "farm-events", uuid.New().String(), []byte("broken"))
	for range 3 {
		publish(t, "farm-events", field, event)
	}
	eventually(t, "wheat in stock", func() bool { return stocks(t, token)["wheat"] > 0 })
	time.Sleep(time.Second)
	if n := stocks(t, token)["wheat"]; n != 9 {
		t.Fatalf("wheat = %v, want 9", n)
	}
}
