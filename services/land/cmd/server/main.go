// Command server はLandサービスを起動する。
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

	"github.com/townseed/townseed/services/land/internal/application"
	"github.com/townseed/townseed/services/land/internal/domain"
	"github.com/townseed/townseed/services/land/internal/infrastructure/messaging"
	"github.com/townseed/townseed/services/land/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/land/internal/presentation/http"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "land")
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

	if err := service.AnnounceTown(ctx); err != nil {
		return err
	}

	client, err := pubsub.NewClient(ctx, env["PUBSUB_PROJECT"])
	if err != nil {
		return err
	}
	defer client.Close()

	var background sync.WaitGroup
	background.Go(func() { messaging.RunRelay(ctx, client, store, logger) })
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.player-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.wallet-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.farm-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.production-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.shop-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.town-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "land.building-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		every(ctx, 10*time.Second, func() {
			count, err := service.ResendStalledPurchases(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("resending purchase requests failed", "error", err)
			} else if count > 0 {
				logger.Warn("purchase requests were resent", "count", count)
			}
		})
	})
	background.Go(func() {
		every(ctx, time.Second, func() {
			expanded, err := service.ExpandTown(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("expanding the town failed", "error", err)
			} else if expanded {
				logger.Info("the town expanded")
			}
			if err := service.UpdateReferencePrices(ctx); err != nil && ctx.Err() == nil {
				logger.Error("updating reference prices failed", "error", err)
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

// every は、ctxが終わるまで、fnを一定の間隔で呼ぶ。前の呼び出しが終わるまで次を始めない。
func every(ctx context.Context, interval time.Duration, fn func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn()
		}
	}
}
