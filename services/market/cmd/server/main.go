// Command server はMarketサービスを起動する。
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

	"github.com/townseed/townseed/services/market/internal/application"
	"github.com/townseed/townseed/services/market/internal/infrastructure/messaging"
	"github.com/townseed/townseed/services/market/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/market/internal/presentation/http"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "market")
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := map[string]string{}
	for _, name := range []string{"DATABASE_URL", "PUBSUB_PROJECT", "AUTH_ISSUER", "AUTH_AUDIENCE", "AUTH_JWKS_URL", "GAME_TIME_RATE"} {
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

	rate, err := strconv.ParseInt(env["GAME_TIME_RATE"], 10, 64)
	if err != nil || rate < 1 {
		return errors.New("GAME_TIME_RATE must be a positive integer")
	}
	service := application.NewService(store, time.Now, rate)

	client, err := pubsub.NewClient(ctx, env["PUBSUB_PROJECT"])
	if err != nil {
		return err
	}
	defer client.Close()

	var background sync.WaitGroup
	background.Go(func() { messaging.RunRelay(ctx, client, store, logger) })
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "market.wallet-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "market.inventory-events", service.HandleEvent, logger)
	})
	background.Go(func() { resendStalledRequests(ctx, service, logger) })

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

// resendStalledRequests は、ctxが終わるまで、結果の届かない依頼を定期的に再送する。
func resendStalledRequests(ctx context.Context, service *application.Service, logger *slog.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			count, err := service.ResendStalled(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("resending stalled requests failed", "error", err)
			} else if count > 0 {
				logger.Warn("stalled requests were resent", "count", count)
			}
		}
	}
}
