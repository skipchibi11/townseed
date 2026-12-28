//go:build e2e

// Package e2e は、起動中の全サービスをHTTPとPub/Subで検証する。
// サービスの停止と、最後の台帳の照合にはDocker Composeを使う。`make test-e2e` で実行する。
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
	farm       = "http://127.0.0.1:18081"
	player     = "http://127.0.0.1:18082"
	land       = "http://127.0.0.1:18083"
	inventory  = "http://127.0.0.1:18084"
	wallet     = "http://127.0.0.1:18086"
	market     = "http://127.0.0.1:18087"
	production = "http://127.0.0.1:18088"
	shop       = "http://127.0.0.1:18089"
	town       = "http://127.0.0.1:18091"
	population = "http://127.0.0.1:18092"
	building   = "http://127.0.0.1:18093"
	pubsub     = "http://127.0.0.1:18085/v1/projects/townseed-local"
	idp        = "http://127.0.0.1:18090"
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

// recovery は、サービスを再起動した後に待つ時間。止まった依頼は、30秒待ってから最長10秒ごとの確認で再送される。
const recovery = 90 * time.Second

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	within(t, 30*time.Second, what, check)
}

func within(t *testing.T, limit time.Duration, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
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

// 依頼の重複配信を確かめるため、依頼をPub/Subへ直接送る。
func TestWalletCommands(t *testing.T) {
	t.Parallel()
	name := "carol-" + uuid.New().String()[:8]
	token := login(t, name)
	expect(t, 401, "", "GET", wallet+"/v1/account", nil)
	expect(t, 201, token, "POST", player+"/v1/players", object{"displayName": name})
	account := func(balance, held float64) func() bool {
		return func() bool {
			code, body := request(t, token, "GET", wallet+"/v1/account", nil)
			return code == 200 && body["balance"] == balance && body["held"] == held
		}
	}
	eventually(t, "starter funds", account(1000, 0))

	hold := uuid.New().String()
	command := func(eventType string, data object) {
		t.Helper()
		data["holdId"] = hold
		event, _ := json.Marshal(object{
			"eventId": uuid.New().String(), "eventType": eventType, "occurredAt": time.Now().UTC(),
			"aggregateId": hold, "correlationId": uuid.New().String(), "data": data,
		})
		for range 3 {
			publish(t, "wallet-commands", hold, event)
		}
	}
	command("wallet.hold_requested.v1", object{
		"payerId": "dev-" + name, "payee": object{"kind": "operator"}, "amount": 400, "purpose": "test_hold",
	})
	eventually(t, "funds held", account(1000, 400))
	command("wallet.settlement_requested.v1", object{})
	eventually(t, "payment settled", account(600, 0))
	// 二重に支払われる場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if !account(600, 0)() {
		t.Fatal("payment was settled more than once")
	}
	if n := len(expect(t, 200, token, "GET", wallet+"/v1/account/transactions", nil)["transactions"].([]any)); n != 2 {
		t.Fatalf("transactions = %d, want 2", n)
	}
}

// 初期資金で2区画を買い、3区画目は残高不足で取り消される。
func TestParcelPurchase(t *testing.T) {
	t.Parallel()
	token, _ := setUp(t, "dave-"+uuid.New().String()[:8])
	rival := login(t, "erin-"+uuid.New().String()[:8])
	eventually(t, "starter funds", func() bool {
		code, _ := request(t, token, "GET", wallet+"/v1/account", nil)
		return code == 200
	})
	var parcels []string
	for _, p := range expect(t, 200, token, "GET", land+"/v1/parcels", nil)["parcels"].([]any) {
		if p.(object)["price"] != nil && len(parcels) < 3 {
			parcels = append(parcels, p.(object)["id"].(string))
		}
	}
	buy := func(parcel, use, status string) object {
		t.Helper()
		key := uuid.New().String()
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if code, body := request(t, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": use}, "Idempotency-Key", key); code != 202 {
					t.Errorf("purchase = %d %v", code, body)
				}
			})
		}
		wg.Wait()
		id := expect(t, 202, token, "POST", land+"/v1/parcels/"+parcel+"/purchases", object{"use": use}, "Idempotency-Key", key)["id"].(string)
		var purchase object
		eventually(t, "purchase "+status, func() bool {
			purchase = expect(t, 200, token, "GET", land+"/v1/purchases/"+id, nil)
			return purchase["status"] == status
		})
		return purchase
	}
	buy(parcels[0], "farmland", "completed")
	buy(parcels[1], "business", "completed")
	if p := parcelOf(t, token, parcels[0]); p["lastSalePrice"] != 500.0 || p["referencePrice"] == nil {
		t.Fatalf("prices of the purchased parcel = %v", p)
	}
	if reason := buy(parcels[2], "farmland", "cancelled")["cancelReason"]; reason != "insufficient_funds" {
		t.Fatalf("cancel reason = %v", reason)
	}
	if account := expect(t, 200, token, "GET", wallet+"/v1/account", nil); account["balance"] != 0.0 || account["held"] != 0.0 {
		t.Fatalf("account = %v", account)
	}
	expect(t, 409, rival, "POST", land+"/v1/parcels/"+parcels[0]+"/purchases", object{"use": "farmland"}, "Idempotency-Key", uuid.New().String())
	// 口座のないプレイヤーの購入も取り消され、区画は販売中に戻る
	id := expect(t, 202, rival, "POST", land+"/v1/parcels/"+parcels[2]+"/purchases", object{"use": "farmland"}, "Idempotency-Key", uuid.New().String())["id"].(string)
	eventually(t, "purchase without an account is cancelled", func() bool {
		return expect(t, 200, rival, "GET", land+"/v1/purchases/"+id, nil)["cancelReason"] == "account_not_found"
	})
	// 農地として買った区画には畑を作れ、商工業地には作れない
	eventually(t, "field on the purchased parcel", func() bool {
		code, _ := request(t, token, "POST", farm+"/v1/fields", object{"parcelId": parcels[0]})
		return code == 201
	})
	eventually(t, "no field on the business parcel", func() bool {
		code, _ := request(t, token, "POST", farm+"/v1/fields", object{"parcelId": parcels[1]})
		if code == 201 {
			t.Fatal("created a field on a business parcel")
		}
		return code == 409
	})
}

// 引当、一部の移転、解除を、重複配信を交えて確かめる。重複させるため、Pub/Subへ直接送る。
func TestInventoryCommands(t *testing.T) {
	t.Parallel()
	seller, _ := setUp(t, "frank-"+uuid.New().String()[:8])
	buyerName := "grace-" + uuid.New().String()[:8]
	buyer := login(t, buyerName)
	sellerID := expect(t, 200, seller, "GET", player+"/v1/players/me", nil)["id"]

	reservation := uuid.New().String()
	command := func(eventType string, data object) {
		t.Helper()
		data["reservationId"] = reservation
		event, _ := json.Marshal(object{
			"eventId": uuid.New().String(), "eventType": eventType, "occurredAt": time.Now().UTC(),
			"aggregateId": reservation, "correlationId": uuid.New().String(), "data": data,
		})
		for range 3 {
			publish(t, "inventory-commands", reservation, event)
		}
	}
	seeds := func(token string, onHand, reserved float64) func() bool {
		return func() bool {
			for _, s := range expect(t, 200, token, "GET", inventory+"/v1/stocks", nil)["stocks"].([]any) {
				if stock := s.(object); stock["item"] == "tomato_seed" {
					return stock["onHand"] == onHand && stock["reserved"] == reserved
				}
			}
			return false
		}
	}
	command("inventory.reservation_requested.v1", object{"ownerId": sellerID, "item": "tomato_seed", "quantity": 3})
	eventually(t, "seeds reserved", seeds(seller, 3, 3))
	command("inventory.transfer_requested.v1", object{"transferId": uuid.New().String(), "recipientId": "dev-" + buyerName, "quantity": 1})
	eventually(t, "seed received", seeds(buyer, 1, 0))
	command("inventory.release_requested.v1", object{})
	eventually(t, "reservation released", seeds(seller, 2, 0))
	// 二重に移る場合に備え、届くはずの時間を待ってから確認する
	time.Sleep(time.Second)
	if !seeds(seller, 2, 0)() || !seeds(buyer, 1, 0)() {
		t.Fatal("seeds were moved more than once")
	}
}

// 出品から購入、残高不足、移転失敗の補償、取り下げまでを、実際の全サービスで確かめる。
func TestTrade(t *testing.T) {
	t.Parallel()
	seller, _ := setUp(t, "heidi-"+uuid.New().String()[:8])
	buyer, _ := setUp(t, "ivan-"+uuid.New().String()[:8])
	balance := func(token string) object {
		_, body := request(t, token, "GET", wallet+"/v1/account", nil)
		return body
	}
	for _, token := range []string{seller, buyer} {
		eventually(t, "starter funds", func() bool { return balance(token)["balance"] == 1000.0 })
	}
	listingIs := func(id, status string, remaining float64) func() bool {
		return func() bool {
			for _, l := range expect(t, 200, seller, "GET", market+"/v1/listings/mine", nil)["listings"].([]any) {
				if l := l.(object); l["id"] == id {
					return l["status"] == status && l["remaining"] == remaining
				}
			}
			return false
		}
	}
	list := func(item string, price, quantity int) string {
		t.Helper()
		id := expect(t, 202, seller, "POST", market+"/v1/listings", object{"item": item, "unitPrice": price, "quantity": quantity},
			"Idempotency-Key", uuid.New().String())["id"].(string)
		eventually(t, "listing open", listingIs(id, "open", float64(quantity)))
		return id
	}
	buy := func(listing string, quantity int, status string, reason any) {
		t.Helper()
		key := uuid.New().String()
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if code, body := request(t, buyer, "POST", market+"/v1/listings/"+listing+"/orders", object{"quantity": quantity}, "Idempotency-Key", key); code != 202 {
					t.Errorf("order = %d %v", code, body)
				}
			})
		}
		wg.Wait()
		id := expect(t, 202, buyer, "POST", market+"/v1/listings/"+listing+"/orders", object{"quantity": quantity}, "Idempotency-Key", key)["id"].(string)
		eventually(t, "order "+status, func() bool {
			order := expect(t, 200, buyer, "GET", market+"/v1/orders/"+id, nil)
			return order["status"] == status && order["cancelReason"] == reason
		})
	}

	wheat := list("wheat_seed", 100, 3)
	buy(wheat, 2, "completed", nil)
	if a, b := balance(seller), balance(buyer); a["balance"] != 1200.0 || b["balance"] != 800.0 || b["held"] != 0.0 {
		t.Fatalf("after the trade: seller %v, buyer %v", a, b)
	}
	if a, b := stocks(t, seller)["wheat_seed"], stocks(t, buyer)["wheat_seed"]; a != 1 || b != 5 {
		t.Fatalf("seeds after the trade: seller %v, buyer %v", a, b)
	}
	expect(t, 202, seller, "POST", market+"/v1/listings/"+wheat+"/withdrawal", nil)
	eventually(t, "listing withdrawn", listingIs(wheat, "withdrawn", 1))

	tomato := list("tomato_seed", 801, 1)
	buy(tomato, 1, "cancelled", "insufficient_funds")
	eventually(t, "remaining restored", listingIs(tomato, "open", 1))

	// 引当だけを先に解除し、商品の移転を失敗させる
	carrot := list("carrot_seed", 100, 3)
	event, _ := json.Marshal(object{
		"eventId": uuid.New().String(), "eventType": "inventory.release_requested.v1", "occurredAt": time.Now().UTC(),
		"aggregateId": carrot, "correlationId": uuid.New().String(), "data": object{"reservationId": carrot},
	})
	publish(t, "inventory-commands", carrot, event)
	eventually(t, "reservation released", func() bool {
		for _, s := range expect(t, 200, seller, "GET", inventory+"/v1/stocks", nil)["stocks"].([]any) {
			if s := s.(object); s["item"] == "carrot_seed" {
				return s["reserved"] == 0.0
			}
		}
		return false
	})
	buy(carrot, 1, "cancelled", "goods_unavailable")
	if b := balance(buyer); b["balance"] != 800.0 || b["held"] != 0.0 {
		t.Fatalf("after compensation: %v", b)
	}
	found := false
	for _, p := range expect(t, 200, buyer, "GET", market+"/v1/market-prices", nil)["marketPrices"].([]any) {
		found = found || (p.(object)["item"] == "wheat_seed" && p.(object)["lastPrice"] == 100.0)
	}
	if !found {
		t.Fatal("wheat_seed has no market price")
	}
}
