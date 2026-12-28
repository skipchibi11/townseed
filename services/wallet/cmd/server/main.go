// Command server はWalletサービスを起動する。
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

	"github.com/townseed/townseed/services/wallet/internal/application"
	"github.com/townseed/townseed/services/wallet/internal/domain"
	"github.com/townseed/townseed/services/wallet/internal/infrastructure/messaging"
	"github.com/townseed/townseed/services/wallet/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/wallet/internal/presentation/http"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "wallet")
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := map[string]string{}
	for _, name := range []string{"DATABASE_URL", "PUBSUB_PROJECT", "AUTH_ISSUER", "AUTH_AUDIENCE", "AUTH_JWKS_URL"} {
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

	starterFunds := domain.StarterFunds
	if value := os.Getenv("STARTER_FUNDS"); value != "" {
		amount, err := strconv.ParseInt(value, 10, 64)
		if err != nil || amount < 1 {
			return errors.New("STARTER_FUNDS must be a positive integer")
		}
		starterFunds = domain.Money(amount)
	}
	service := application.NewService(store, time.Now, starterFunds)

	client, err := pubsub.NewClient(ctx, env["PUBSUB_PROJECT"])
	if err != nil {
		return err
	}
	defer client.Close()

	var background sync.WaitGroup
	background.Go(func() { messaging.RunRelay(ctx, client, store, logger) })
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "wallet.player-events", service.HandleEvent, logger)
	})
	background.Go(func() {
		messaging.RunSubscriber(ctx, client, "wallet.wallet-commands", service.HandleEvent, logger)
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
