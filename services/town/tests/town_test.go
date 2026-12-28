//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/town/internal/application"
	"github.com/townseed/townseed/services/town/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/town/internal/presentation/http"
)

func TestScenery(t *testing.T) {
	pool := openDatabase(t, "fields, workshops, shops, houses, population, outbox")
	service := application.NewService(persistence.NewStore(pool), time.Now)
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	handle := func(eventType, format string, args ...any) error {
		return service.HandleEvent(t.Context(), application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)})
	}
	expect := func(want string) {
		t.Helper()
		code, body := call(t, handler, "bob", "GET", "/v1/scenery", "")
		if got, _ := json.Marshal(body); code != http.StatusOK || string(got) != want {
			t.Fatalf("got %d %s\nwant %s", code, got, want)
		}
	}
	expect(`{"fields":[],"houses":[],"landscape":{"nextAt":50,"stage":1},"shops":[],"workshops":[]}`)

	// 順序が入れ替わり、重複しながら同時に届いても、最も新しい版の様子になる
	field, workshop, shop, house := uuid.New().String(), uuid.New().String(), uuid.New().String(), uuid.New().String()
	var wg sync.WaitGroup
	const latest = 20
	for _, i := range rand.Perm(2 * latest) {
		version := i%latest + 1
		wg.Go(func() {
			crop := `"crop":null,"startedAt":null,"maturesAt":null`
			if version%2 == 0 {
				crop = fmt.Sprintf(`"crop":"wheat","startedAt":%d,"maturesAt":%d`, version, version+100)
			}
			for _, err := range []error{
				handle("farm.field_updated.v1", `{"fieldId":%q,"parcelId":%q,%s,"version":%d}`, uuid.New().String(), field, crop, version),
				handle("production.workshop_updated.v1", `{"workshopId":%q,"parcelId":%q,"working":%t,"version":%d}`, uuid.New().String(), workshop, version%2 == 0, version),
				handle("shop.shop_updated.v1", `{"shopId":%q,"parcelId":%q,"stocked":%t,"visits":%d,"version":%d}`, uuid.New().String(), shop, version%2 == 0, version, version),
				handle("building.house_updated.v1", `{"houseId":%q,"parcelId":%q,"completed":%t,"version":%d}`, uuid.New().String(), house, version%2 == 0, version),
				handle("population.population_updated.v1", `{"population":%d,"version":%d}`, version*10, version),
			} {
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	expect(fmt.Sprintf(`{"fields":[{"crop":"wheat","maturesAt":120,"parcelId":%q,"startedAt":20}],"houses":[{"completed":true,"parcelId":%q}],"landscape":{"nextAt":400,"stage":3},"shops":[{"parcelId":%q,"stocked":true,"visits":20}],"workshops":[{"parcelId":%q,"working":true}]}`, field, house, shop, workshop))

	// 収穫すると、作物のない畑に戻る
	if err := handle("farm.field_updated.v1", `{"parcelId":%q,"crop":null,"startedAt":null,"maturesAt":null,"version":%d}`, field, latest+1); err != nil {
		t.Fatal(err)
	}
	expect(fmt.Sprintf(`{"fields":[{"crop":null,"maturesAt":null,"parcelId":%q,"startedAt":null}],"houses":[{"completed":true,"parcelId":%q}],"landscape":{"nextAt":400,"stage":3},"shops":[{"parcelId":%q,"stocked":true,"visits":20}],"workshops":[{"parcelId":%q,"working":true}]}`, field, house, shop, workshop))

	// 撤去した設備は消え、遅れて届いた古い通知では戻らない。作り直すと、また現れる
	const none = `{"fields":[],"houses":[],"landscape":{"nextAt":400,"stage":3},"shops":[],"workshops":[]}`
	facilities := func(suffix string, version int) {
		t.Helper()
		for _, err := range []error{
			handle("farm.field_updated.v1", `{"parcelId":%q,"crop":null,"startedAt":null,"maturesAt":null,"version":%d%s}`, field, version, suffix),
			handle("production.workshop_updated.v1", `{"parcelId":%q,"working":false,"version":%d%s}`, workshop, version, suffix),
			handle("shop.shop_updated.v1", `{"parcelId":%q,"stocked":false,"visits":0,"version":%d%s}`, shop, version, suffix),
			handle("building.house_updated.v1", `{"parcelId":%q,"completed":false,"version":%d%s}`, house, version, suffix),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	facilities(`,"removed":true`, latest+3)
	expect(none)
	facilities("", latest+2)
	expect(none)
	facilities("", latest+4)
	expect(fmt.Sprintf(`{"fields":[{"crop":null,"maturesAt":null,"parcelId":%q,"startedAt":null}],"houses":[{"completed":false,"parcelId":%q}],"landscape":{"nextAt":400,"stage":3},"shops":[{"parcelId":%q,"stocked":false,"visits":0}],"workshops":[{"parcelId":%q,"working":false}]}`, field, house, shop, workshop))

	// 人口が最後の段階に達すると次はなくなり、減れば前の段階に戻る
	for i, stage := range []struct {
		population int
		want       string
	}{{400, `{"nextAt":null,"stage":4}`}, {49, `{"nextAt":50,"stage":1}`}} {
		if err := handle("population.population_updated.v1", `{"population":%d,"version":%d}`, stage.population, latest+1+i); err != nil {
			t.Fatal(err)
		}
		_, body := call(t, handler, "bob", "GET", "/v1/scenery", "")
		if got, _ := json.Marshal(body["landscape"]); string(got) != stage.want {
			t.Fatalf("%d residents: got %s, want %s", stage.population, got, stage.want)
		}
	}

	// 景観の段階は、人口を保存したときだけ知らせる。最後の通知は今の段階になり、重複や古い人口では知らせない
	announced := count(t, pool, "SELECT count(*) FROM outbox")
	if saved := count(t, pool, "SELECT count(DISTINCT envelope->'data'->>'version') FROM outbox"); saved != announced || announced < 3 {
		t.Fatalf("%d notifications for %d versions", announced, saved)
	}
	for _, version := range []int{latest + 2, latest} {
		if err := handle("population.population_updated.v1", `{"population":400,"version":%d}`, version); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM outbox"); n != announced {
		t.Fatalf("notifications = %d, want %d", n, announced)
	}
	if stage := count(t, pool, "SELECT (envelope->'data'->>'stage')::int FROM outbox WHERE aggregate_id = 'town' ORDER BY id DESC LIMIT 1"); stage != 1 {
		t.Fatalf("last stage = %d, want 1", stage)
	}

	// 壊れた通知は保存せず、再配信に任せる
	if err := handle("farm.field_updated.v1", `{"parcelId":%q,"crop":"wheat","startedAt":null,"maturesAt":null,"version":99}`, field); err == nil {
		t.Fatal("broken event was accepted")
	}
}
