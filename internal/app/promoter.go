package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/makershub/mergebot/internal/domain"
)

type Promoter struct {
	reader PullRequestReader
	writer PullRequestWriter
	valve  *GateValve
	queue  Enqueuer
}

func NewPromoter(reader PullRequestReader, writer PullRequestWriter, valve *GateValve, queue Enqueuer) *Promoter {
	return &Promoter{reader: reader, writer: writer, valve: valve, queue: queue}
}

// Promote põe na fila os filhos diretos do PR que entrou. Quem troca o destino é a reconciliação
// de cada filho, um por vez e só quando há vaga nas máquinas de teste.
func (p *Promoter) Promote(ctx context.Context, merged domain.PullRequest) error {
	if merged.StackExcluded {
		return nil
	}
	open, err := p.reader.OpenPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("listar PRs abertos para promover a pilha: %w", err)
	}
	for _, child := range domain.Children(merged.SourceBranch, open) {
		p.queue.Add(child.ID)
	}
	return p.closeBranch(ctx, merged, open)
}

// Retarget leva child para onde o pai entrou, se houver vaga para o gate que a troca inicia. Diz
// se trocou. O último filho a sair apaga a branch do pai, quando o pai pediu. Não reenfileira o
// filho: o aviso da troca faz isso, e no modo sombra, em que nada muda, reenfileirar vira laço.
func (p *Promoter) Retarget(ctx context.Context, child, parent domain.PullRequest) (bool, error) {
	moved := child
	moved.DestinationBranch = parent.DestinationBranch
	started, err := p.valve.Start(ctx, child.ID, func(ctx context.Context) error {
		return p.writer.Retarget(ctx, moved)
	})
	if err != nil {
		return false, fmt.Errorf("trocar o destino do PR #%d: %w", child.ID, err)
	}
	if !started {
		return false, nil
	}
	if !parent.CloseSourceBranch {
		return true, nil
	}
	open, err := p.reader.OpenPullRequests(ctx)
	if err != nil {
		return true, fmt.Errorf("listar PRs abertos para fechar a branch %q: %w", parent.SourceBranch, err)
	}
	return true, p.closeBranch(ctx, parent, open)
}

// StartGate inicia o gate de um PR quando a plataforma não iniciou sozinha. Diz se havia vaga.
func (p *Promoter) StartGate(ctx context.Context, pr domain.PullRequest) (bool, error) {
	started, err := p.valve.Start(ctx, pr.ID, func(ctx context.Context) error {
		return p.writer.TriggerGate(ctx, pr)
	})
	if err != nil {
		return false, fmt.Errorf("iniciar o gate do PR #%d: %w", pr.ID, err)
	}
	return started, nil
}

// closeBranch apaga a branch do PR que entrou, a pedido dele. Enquanto houver PR aberto apontando
// para ela, mesmo rascunho ou de fork, a branch fica: apagá-la deixaria esse PR sem destino.
func (p *Promoter) closeBranch(ctx context.Context, merged domain.PullRequest, open []domain.PullRequest) error {
	inUse := slices.ContainsFunc(open, func(pr domain.PullRequest) bool {
		return pr.IsOpen() && pr.DestinationBranch == merged.SourceBranch
	})
	if !merged.CloseSourceBranch || inUse {
		return nil
	}
	return p.writer.DeleteBranch(ctx, merged.SourceBranch)
}
