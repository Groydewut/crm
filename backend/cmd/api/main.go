package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"business-management/internal/config"
	"business-management/internal/database"
	transporthttp "business-management/internal/transport/http"

	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load(".env", "../.env")

	cfg, err := config.Load()
	if err != nil {
		_, _ = os.Stderr.WriteString("configuration error: " + err.Error() + "\n")
		os.Exit(1)
	}

	logger := newLogger(cfg.AppEnv)
	if err := run(cfg, logger); err != nil {
		logger.Error("application stopped with an error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(cfg config.Config, logger *slog.Logger) error {
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelStartup()

	pool, err := database.NewPool(startupCtx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	logger.Info("database connection established")

	api := transporthttp.NewServer(cfg, logger, pool)

	shutdownCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("HTTP server started", slog.String("address", cfg.HTTPAddr), slog.String("environment", cfg.AppEnv))
		if err := api.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
		close(serverErrors)
	}()

	select {
	case err := <-serverErrors:
		if err != nil {
			return err
		}
		return nil
	case <-shutdownCtx.Done():
		logger.Info("shutdown signal received")
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := api.Shutdown(ctx); err != nil {
		_ = api.Close()
		return err
	}

	logger.Info("HTTP server stopped gracefully")
	return nil
}

func newLogger(appEnv string) *slog.Logger {
	if appEnv == "production" {
		return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
