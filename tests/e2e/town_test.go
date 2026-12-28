//go:build e2e

package e2e

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"uuid"
)

// scenery は、街の様子からkindの中のparcelを探す。なければnilを返す。
func scenery(t *testing.T, token, kind, parcel string) object {
	t.Helper()
	code, body := request(t, token, "GET", town+"/v1/scenery", nil)
	if code != 200 {
		return nil
	}
	for _, item := range body[kind].([]any) {
		if item := item.(object); item["parcelId"] == parcel {
			return item
		}
	}
	return nil
}

// 畑、加工場、店舗の様子は、ほかのプレイヤーにも見える。所有者、在庫、売り上げは見えない。
// Townが止まっていた間の変化も、復旧後に見える。
// 加工場と店舗を使うため、それらを止めるテストと重ならないよう、t.Parallelを付けない。
func TestTown(t *testing.T) {
	name := "rosa-" + uuid.New().String()[:8]
	owner, field := setUp(t, name)
	visitor := login(t, "guest-"+uuid.New().String()[:8])
	expect(t, 401, "", "GET", town+"/v1/scenery", nil)
	eventually(t, "starter funds", func() bool { return account(t, owner)["balance"] == 1000.0 })

	farmland := expect(t, 200, owner, "GET", farm+"/v1/fields", nil)["fields"].([]any)[0].(object)["parcelId"].(string)
	eventually(t, "empty field", func() bool {
		f := scenery(t, visitor, "fields", farmland)
		return f != nil && f["crop"] == nil
	})
	expect(t, 202, owner, "POST", farm+"/v1/fields/"+field+"/plantings", object{"crop": "wheat"}, "Idempotency-Key", uuid.New().String())
	eventually(t, "wheat growing", func() bool {
		f, p := scenery(t, visitor, "fields", farmland), planting(t, owner)
		return f["crop"] == "wheat" && f["maturesAt"] == p["maturesAt"] && f["startedAt"] == p["startedAt"]
	})

	business := buyBusinessParcel(t, owner, 5)
	workshop := installWorkshop(t, owner, business)
	shopID := installShop(t, owner, business)
	eventually(t, "idle facilities", func() bool {
		w, s := scenery(t, visitor, "workshops", business), scenery(t, visitor, "shops", business)
		return w["working"] == false && s["stocked"] == false && s["visits"] == 0.0
	})
	receive(t, name, owner, "wheat", 60)
	receive(t, name, owner, "bread", 12)
	run := startRun(t, owner, workshop, "flour", 10) // ゲーム内の10日
	eventually(t, "working", func() bool { return scenery(t, visitor, "workshops", business)["working"] == true })

	if _, err := compose("kill", "town"); err != nil {
		t.Fatal(err)
	}
	bread := placeDisplay(t, owner, shopID, 1, "bread", 40, 12) // 3日で売り切れる
	eventually(t, "wheat harvested", func() bool {
		code, _ := request(t, owner, "POST", farm+"/v1/plantings/"+planting(t, owner)["id"].(string)+"/harvest", nil)
		return code == 200
	})
	eventually(t, "flour finished", func() bool { return status(t, owner, production+"/v1/runs/"+run) == "completed" })
	eventually(t, "bread sold out", func() bool { return display(t, owner, bread)["status"] == "sold_out" })
	if _, err := compose("up", "--detach", "--wait", "--no-build", "--no-deps", "town"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "changes during the downtime", func() bool {
		f, w, s := scenery(t, visitor, "fields", farmland), scenery(t, visitor, "workshops", business), scenery(t, visitor, "shops", business)
		visits, _ := s["visits"].(float64)
		return f != nil && f["crop"] == nil && w["working"] == false && s["stocked"] == false && visits >= 1 && visits <= 3
	})

	for kind, want := range map[string][]string{
		"fields": {"crop", "maturesAt", "parcelId", "startedAt"}, "workshops": {"parcelId", "working"}, "shops": {"parcelId", "stocked", "visits"},
	} {
		parcel := business
		if kind == "fields" {
			parcel = farmland
		}
		var keys []string
		for key := range scenery(t, visitor, kind, parcel) {
			keys = append(keys, key)
		}
		if slices.Sort(keys); !slices.Equal(keys, want) {
			t.Errorf("%s shows %v, want %v", kind, keys, want)
		}
	}
	if raw, _ := json.Marshal(expect(t, 200, visitor, "GET", town+"/v1/scenery", nil)); strings.Contains(string(raw), name) {
		t.Error("scenery contains the owner")
	}
}
