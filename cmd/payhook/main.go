// Command payhook receives payment webhooks over HTTP, stores them once,
// and applies them to payments in the background.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ozor/payhook/internal/config"
	"github.com/ozor/payhook/internal/httpapi"
	"github.com/ozor/payhook/internal/store"
	"github.com/ozor/payhook/internal/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("payhook stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}

	// ctx is cancelled on Ctrl+C or SIGTERM (what Docker and Kubernetes send).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}

	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return err
	}

	st := store.New(db)
	if err := st.Migrate(ctx); err != nil {
		return err
	}

	api := &httpapi.Handler{
		Secrets: cfg.Secrets,
		Store:   st,
		Logger:  log,
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	policy := store.RetryPolicy{
		MaxAttempts: cfg.MaxAttempts,
		Backoff: func(attempt int) time.Duration {
			return worker.Backoff(attempt, cfg.RetryBase, cfg.RetryMax)
		},
	}

	workers := &worker.Pool{
		Processor: worker.ProcessorFunc(func(ctx context.Context) (bool, error) {
			return st.ProcessNext(ctx, policy)
		}),
		Workers:      cfg.Workers,
		PollInterval: cfg.PollInterval,
		Logger:       log,
	}

	var (
		wg   sync.WaitGroup
		errs = make(chan error, 2)
	)

	wg.Add(2)

	go func() {
		defer wg.Done()
		if err := workers.Run(ctx); err != nil {
			errs <- err
			stop()
		}
	}()

	go func() {
		defer wg.Done()
		log.Info("listening", "addr", cfg.Addr, "workers", cfg.Workers)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")

	// Let in-flight requests finish, but not forever.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "err", err)
	}

	// Workers stop on ctx cancellation. A transaction interrupted mid-way is
	// rolled back, so its event stays pending and is processed after restart.
	wg.Wait()
	close(errs)

	return <-errs // nil when the channel is empty
}
