//go:build integration

package tests

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/land/internal/application"
	"github.com/townseed/townseed/services/land/internal/domain"
	"github.com/townseed/townseed/services/land/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/land/internal/presentation/http"
)

func registered(player string) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: "player.registered.v1", Data: fmt.Appendf(nil, `{"playerId":%q}`, player)}
}

func TestStarterParcelGrant(t *testing.T) {
	pool := openDatabase(t, "parcel_purchases, starter_grants, outbox, processed_events")
	if _, err := pool.Exec(t.Context(), "UPDATE parcels SET owner_id = NULL, land_use = NULL, asking_price = NULL, version = 0"); err != nil {
		t.Fatal(err)
	}
	service := application.NewService(persistence.NewStore(pool), time.Now, domain.Calendar{Rate: 24})
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))

	// 重複配信でも、別のイベントとして再通知されても、付与は1回だけ
	event := registered("alice")
	for _, e := range []application.InboundEvent{event, event, registered("alice")} {
		if err := service.HandleEvent(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM parcels WHERE owner_id = 'alice'"); n != 1 {
		t.Fatalf("alice owns %d parcels, want 1", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM outbox"); n != 1 {
		t.Fatalf("events = %d, want 1", n)
	}

	// 残り127区画を同時に付与しても重ならず、使い切ったらエラーになる
	var wg sync.WaitGroup
	for i := range 127 {
		wg.Go(func() {
			if err := service.HandleEvent(t.Context(), registered(fmt.Sprintf("p%d", i))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := count(t, pool, "SELECT count(DISTINCT owner_id) FROM parcels WHERE starter"); n != 128 {
		t.Fatalf("owners = %d, want 128", n)
	}
	if err := service.HandleEvent(t.Context(), registered("late")); !errors.Is(err, domain.ErrNoParcelsLeft) {
		t.Fatalf("got %v", err)
	}

	code, body := call(t, handler, "alice", "GET", "/v1/parcels", "")
	parcels, _ := body["parcels"].([]any)
	if code != http.StatusOK || len(parcels) != 256 {
		t.Fatalf("got %d with %d parcels", code, len(parcels))
	}
	seen := map[any]int{}
	uses := map[any]int{}
	for _, p := range parcels {
		seen[p.(map[string]any)["ownership"]]++
		uses[p.(map[string]any)["use"]]++
	}
	if seen["mine"] != 1 || seen["other"] != 127 || seen["none"] != 128 {
		t.Fatalf("ownership = %v", seen)
	}
	if uses["farmland"] != 128 || uses[nil] != 128 {
		t.Fatalf("uses = %v", uses)
	}
}
