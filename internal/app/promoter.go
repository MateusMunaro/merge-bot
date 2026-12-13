package app

import (
	"context"
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

type Promoter struct {
	reader PullRequestReader
	writer PullRequestWriter
	queue  Enqueuer
	target string
}

func NewPromoter(reader PullRequestReader, writer PullRequestWriter, queue Enqueuer, target string) *Promoter {
	return &Promoter{reader: reader, writer: writer, queue: queue, target: target}
}

func (p *Promoter) Promote(ctx context.Context, merged domain.PullRequest) error {
	if merged.StackExcluded {
		return nil
	}
	open, err := p.reader.OpenPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("listar PRs abertos para promover a pilha: %w", err)
	}
	if err := p.Retarget(ctx, merged.SourceBranch, open); err != nil {
		return err
	}
	if merged.CloseSourceBranch {
		return p.writer.DeleteBranch(ctx, merged.SourceBranch)
	}
	return nil
}

func (p *Promoter) Retarget(ctx context.Context, parentBranch string, open []domain.PullRequest) error {
	for _, step := range domain.PlanRetarget(parentBranch, p.target, open) {
		if err := p.apply(ctx, step); err != nil {
			return fmt.Errorf("aplicar %s no PR #%d: %w", step.Kind, step.PullRequest.ID, err)
		}
	}
	for _, child := range domain.Children(parentBranch, open) {
		p.queue.Add(child.ID)
	}
	return nil
}

func (p *Promoter) apply(ctx context.Context, step domain.Step) error {
	switch step.Kind {
	case domain.StepRetarget:
		return p.writer.Retarget(ctx, step.PullRequest)
	case domain.StepTriggerGate:
		return p.writer.TriggerGate(ctx, step.PullRequest)
	default:
		return fmt.Errorf("passo desconhecido %q", step.Kind)
	}
}
