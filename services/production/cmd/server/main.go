// Command server はProductionサービスを起動する。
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

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/internal/domain"
	"github.com/townseed/townseed/services/production/internal/infrastructure/messaging"
	"github.com/townseed/townseed/services/production/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/production/internal/presentation/http"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "production")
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
	var maxWork int64
	if value := os.Getenv("MAX_WORK_SECONDS"); value != "" {
		if maxWork, err = strconv.ParseInt(value, 10, 64); err != nil || maxWork < 1 {
			return errors.New("MAX_WORK_SECONDS must be a positive integer")
		}
	}
	service := application.NewService(store, time.Now, domain.Calendar{Epoch: epoch, Rate: rate, MaxWorkSeconds: maxWork})

	client, err := pubsub.NewClient(ctx, env["PUBSUB_PROJECT"])
	if err != nil {
		return err
	}
	defer client.Close()

	var background sync.WaitGroup
	background.Go(func() { messaging.RunRelay(ctx, client, store, logger) })
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "production.land-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "production.wallet-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "production.inventory-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		every(ctx, time.Second, func() {
			if _, err := service.FinishDueRuns(ctx); err != nil && ctx.Err() == nil {
				logger.Error("finishing due runs failed", "error", err)
			}
		})
	})
	background.Go(func() {
		every(ctx, 10*time.Second, func() {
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
