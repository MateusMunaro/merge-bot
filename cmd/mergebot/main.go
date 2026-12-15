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

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/makershub/mergebot/internal/adapters/bitbucket"
	"github.com/makershub/mergebot/internal/adapters/eventlog"
	"github.com/makershub/mergebot/internal/adapters/github"
	"github.com/makershub/mergebot/internal/adapters/postgres"
	"github.com/makershub/mergebot/internal/adapters/webhook"
	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/config"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
	"github.com/makershub/mergebot/internal/workqueue"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("bot de merge encerrou com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv, rules.DefaultSensitivePatterns)
	if err != nil {
		return err
	}
	client, err := newProvider(cfg)
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogLevel)
	mode, err := app.ParseMode(cfg.Mode)
	if err != nil {
		return err
	}
	policy, err := rules.DefaultPolicy(rules.Config{
		TargetBranch: cfg.TargetBranch, SensitivePatterns: cfg.SensitivePatterns, MinApprovals: cfg.MinApprovals,
	})
	if err != nil {
		return err
	}
	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	logger.Info("bot de merge iniciando", "provider", cfg.Provider, "mode", mode, "target", cfg.TargetBranch, "policy", policy.Version)
	return newService(cfg, mode, policy, pool, client, logger).run(ctx)
}

type provider interface {
	app.PullRequestReader
	app.PullRequestWriter
	app.Commenter
}

func newProvider(cfg config.Config) (provider, error) {
	if cfg.Provider == "github" {
		return github.NewClient(cfg.GitHub)
	}
	return bitbucket.NewClient(bitbucket.Config(cfg.Bitbucket)), nil
}

type service struct {
	workers *workqueue.Pool[domain.PRID]
	sweeper *app.Sweeper
	relay   *app.Relay
	server  *http.Server
}

func newService(cfg config.Config, mode app.Mode, policy domain.Policy, pool *pgxpool.Pool, client provider, logger *slog.Logger) *service {
	queue := workqueue.New[domain.PRID]()
	pending := postgres.NewPendingMerges(pool)
	load, _ := client.(app.LoadReader)
	reconciler := app.Assemble(app.Components{
		Reader:    client,
		Writer:    client,
		Commenter: client,
		Leases:    postgres.NewLeases(pool),
		Pending:   pending,
		Failures:  postgres.NewMergeFailures(pool),
		Recorder:  postgres.NewDecisions(pool),
		Comments:  postgres.NewComments(pool),
		Load:      load,
		Queue:     queue,
		Clock:     app.SystemClock{},
	}, app.Settings{
		Mode:               mode,
		Policy:             policy,
		TargetBranch:       cfg.TargetBranch,
		LeaseTTL:           cfg.LeaseTTL,
		PendingTimeout:     cfg.PendingTimeout,
		MaxActivePipelines: cfg.MaxActivePipelines,
	}, logger)
	sweeper := app.NewSweeper(client, cfg.TargetBranch, pending, queue, cfg.SweepInterval, logger)
	workers := workqueue.NewPool(queue, reconciler.Reconcile, workqueue.NewBackoff[domain.PRID](time.Second, time.Minute),
		workqueue.PoolConfig{Workers: cfg.Workers, IsTransient: func(err error) bool { return errors.Is(err, app.ErrRetryLater) }}, logger)
	relay := app.NewRelay(postgres.NewOutbox(pool), eventlog.NewPublisher(logger), cfg.RelayInterval, logger)
	deliveries := postgres.NewDeliveries(pool)
	hookPath := "/webhooks/bitbucket"
	hook := webhook.NewHandler(cfg.WebhookSecret, deliveries, queue, sweeper, logger)
	if cfg.Provider == "github" {
		hookPath = "/webhooks/github"
		hook = webhook.NewGitHubHandler(cfg.WebhookSecret, cfg.GitHub.Repository, cfg.GitHub.InstallationID, deliveries, queue, sweeper, logger)
	}
	return &service{
		workers: workers,
		sweeper: sweeper,
		relay:   relay,
		server:  &http.Server{Addr: cfg.HTTPAddr, Handler: routes(hookPath, hook, pool), ReadHeaderTimeout: 10 * time.Second},
	}
}

func routes(hookPath string, hook http.Handler, pool *pgxpool.Pool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST "+hookPath, hook)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "banco indisponível", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func (s *service) run(ctx context.Context) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.workers.Run(gctx) })
	g.Go(func() error { return s.sweeper.Run(gctx) })
	g.Go(func() error { return s.relay.Run(gctx) })
	g.Go(func() error { return serve(gctx, s.server) })
	return g.Wait()
}

func serve(ctx context.Context, server *http.Server) error {
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl = slog.LevelInfo
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
	slog.SetDefault(logger)
	return logger
}
