// Command server はPopulationサービスを起動する。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"cloud.google.com/go/pubsub/v2"

	"github.com/townseed/townseed/services/population/internal/application"
	"github.com/townseed/townseed/services/population/internal/domain"
	"github.com/townseed/townseed/services/population/internal/infrastructure/messaging"
	"github.com/townseed/townseed/services/population/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/population/internal/presentation/http"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "population")
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := map[string]string{}
	for _, name := range []string{"DATABASE_URL", "PUBSUB_PROJECT", "AUTH_ISSUER", "AUTH_AUDIENCE", "AUTH_JWKS_URL", "GAME_EPOCH", "GAME_TIME_RATE"} {
		if env[name] = os.Getenv(name); env[name] == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	port := os.Getenv("PORT") // Cloud Runが指定する環境変数
	if port == "" {
		port = "8080"
	}

	pool, err := persistence.Open(ctx, env["DATABASE_URL"])
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := persistence.Migrate(ctx, pool); err != nil {
		return err
	}
	store := persistence.NewStore(pool)

	epoch, err := time.Parse(time.RFC3339, env["GAME_EPOCH"])
	if err != nil {
		return fmt.Errorf("GAME_EPOCH: %w", err)
	}
	rate, err := strconv.ParseInt(env["GAME_TIME_RATE"], 10, 64)
	if err != nil || rate < 1 {
		return errors.New("GAME_TIME_RATE must be a positive integer")
	}
	service := application.NewService(store, time.Now, domain.Calendar{Epoch: epoch, Rate: rate})

	client, err := pubsub.NewClient(ctx, env["PUBSUB_PROJECT"])
	if err != nil {
		return err
	}
	defer client.Close()

	// 依頼の結果が届いたら、次の確認を待たずに続きを進める。停止中に過ぎた日にも早く追いつく
	wake := make(chan struct{}, 1)
	handleResult := func(ctx context.Context, event application.InboundEvent) error {
		if err := service.HandleEvent(ctx, event); err != nil {
			return err
		}
		switch event.Type {
		case "wallet.allowance_completed.v1", "building.rent_completed.v1", "shop.purchase_completed.v1":
			select {
			case wake <- struct{}{}:
			default: // すでに知らせている
			}
		}
		return nil
	}

	var background sync.WaitGroup
	background.Go(func() { messaging.RunRelay(ctx, client, store, logger) })
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "population.land-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "population.wallet-events", handleResult, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "population.shop-events", handleResult, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "population.building-events", handleResult, logger)
	})
	background.Go(func() {
		every(ctx, time.Second, wake, func() {
			if _, err := service.Advance(ctx); err != nil && ctx.Err() == nil {
				logger.Error("advancing the population failed", "error", err)
			}
		})
	})
	background.Go(func() {
		every(ctx, 10*time.Second, nil, func() {
			count, err := service.ResendStalled(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("resending stalled requests failed", "error", err)
			} else if count > 0 {
				logger.Warn("stalled requests were resent", "count", count)
			}
		})
	})

	authenticate := httpapi.NewTokenVerifier(env["AUTH_ISSUER"], env["AUTH_AUDIENCE"], env["AUTH_JWKS_URL"])
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           httpapi.NewHandler(service, pool, authenticate, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	logger.Info("server started", "port", port)

	select {
	case err = <-serveErr:
		stop()
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err = server.Shutdown(shutdownCtx)
	}
	background.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// every は、ctxが終わるまで、fnを一定の間隔と、wakeが届いたときに呼ぶ。前の呼び出しが終わるまで次を始めない。
func every(ctx context.Context, interval time.Duration, wake <-chan struct{}, fn func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn()
		case <-wake:
			fn()
		}
	}
}
