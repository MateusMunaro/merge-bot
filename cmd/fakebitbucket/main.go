package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/makershub/mergebot/internal/fakebitbucket"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, logger); err != nil {
		logger.Error("bitbucket falso encerrou com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	emitter := emitterFrom(os.Getenv("BOT_WEBHOOK_URL"), os.Getenv("WEBHOOK_SECRET"), logger)
	fake := fakebitbucket.New(emitter, logger, fakebitbucket.WithAsyncEmission())
	if path := os.Getenv("SCENARIO_FILE"); path != "" {
		if err := loadScenario(fake, path); err != nil {
			return err
		}
	}
	addr := os.Getenv("FAKE_ADDR")
	if addr == "" {
		addr = ":9090"
	}
	server := &http.Server{Addr: addr, Handler: fake.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	logger.Info("bitbucket falso no ar", "addr", addr)
	select {
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func emitterFrom(url, secret string, logger *slog.Logger) fakebitbucket.Emitter {
	if url == "" {
		return fakebitbucket.SilentEmitter{}
	}
	return fakebitbucket.NewHTTPEmitter(url, secret, logger)
}

func loadScenario(fake *fakebitbucket.Server, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var scenario fakebitbucket.Scenario
	if err := json.Unmarshal(raw, &scenario); err != nil {
		return err
	}
	fake.Load(scenario)
	return nil
}
