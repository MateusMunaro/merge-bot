package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

const (
	// gateLease não colide com a trava de uma branch: nome de branch não pode ter espaço.
	gateLease = "início de gate"
	// gateSpacing é o respiro entre dois gates iniciados pelo bot. A trava fica presa por esse
	// tempo para que a próxima contagem já enxergue o pipeline que acabou de ser pedido: o
	// Bitbucket leva alguns segundos para criá-lo depois da troca de destino.
	gateSpacing = 30 * time.Second
)

// LoadReader conta os pipelines que estão na fila ou rodando no repositório inteiro.
type LoadReader interface {
	ActivePipelines(ctx context.Context) (int, error)
}

// GateValve decide se o bot pode iniciar mais um pipeline agora. Ela só controla a carga que o
// próprio bot cria; os pipelines de push continuam por conta de quem faz o push.
type GateValve struct {
	load   LoadReader
	leases LeaseManager
	max    int
}

// NewGateValve com max zero não limita nada.
func NewGateValve(load LoadReader, leases LeaseManager, max int) *GateValve {
	return &GateValve{load: load, leases: leases, max: max}
}

// Start roda start se houver vaga, e diz se rodou.
func (v *GateValve) Start(ctx context.Context, id domain.PRID, start func(context.Context) error) (bool, error) {
	if v.max <= 0 || v.load == nil {
		return true, start(ctx)
	}
	lease, acquired, err := v.leases.Acquire(ctx, gateLease, HolderFor(id), gateSpacing)
	if err != nil {
		return false, fmt.Errorf("pegar a vez de iniciar um gate: %w", err)
	}
	if !acquired {
		return false, nil
	}
	active, err := v.load.ActivePipelines(ctx)
	if err != nil {
		return false, errors.Join(fmt.Errorf("contar pipelines ativos: %w", err), v.release(ctx, lease))
	}
	if active >= v.max {
		return false, v.release(ctx, lease)
	}
	if err := start(ctx); err != nil {
		return false, errors.Join(err, v.release(ctx, lease))
	}
	return true, nil
}

func (v *GateValve) release(ctx context.Context, lease Lease) error {
	return v.leases.Release(context.WithoutCancel(ctx), lease)
}
