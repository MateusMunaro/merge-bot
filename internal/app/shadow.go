package app

import (
	"context"
	"log/slog"

	"github.com/makershub/mergebot/internal/domain"
)

type ShadowWriter struct {
	logger *slog.Logger
}

func NewShadowWriter(logger *slog.Logger) *ShadowWriter {
	return &ShadowWriter{logger: logger}
}

func WriterFor(mode Mode, live PullRequestWriter, logger *slog.Logger) PullRequestWriter {
	if mode == ModeLive {
		return live
	}
	return NewShadowWriter(logger)
}

func (w *ShadowWriter) Merge(ctx context.Context, pr domain.PullRequest) (MergeResult, error) {
	w.logger.InfoContext(ctx, "faria o merge", "pr", pr.ID, "head", pr.HeadSHA)
	return MergeResult{Outcome: MergeSimulated}, nil
}

func (w *ShadowWriter) Retarget(ctx context.Context, pr domain.PullRequest) error {
	w.logger.InfoContext(ctx, "trocaria o destino", "pr", pr.ID, "destination", pr.DestinationBranch)
	return nil
}

func (w *ShadowWriter) TriggerGate(ctx context.Context, pr domain.PullRequest) error {
	w.logger.InfoContext(ctx, "dispararia o gate", "pr", pr.ID)
	return nil
}

func (w *ShadowWriter) DeleteBranch(ctx context.Context, branch string) error {
	w.logger.InfoContext(ctx, "apagaria a branch", "branch", branch)
	return nil
}

func ReporterFor(mode Mode, comments Reporter) Reporter {
	if mode == ModeOff {
		return SilentReporter{}
	}
	return comments
}
