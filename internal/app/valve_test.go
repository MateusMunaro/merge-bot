package app_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/adapters/memory"
	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

type manualClock struct{ now atomic.Int64 }

func (c *manualClock) Now() time.Time          { return time.Unix(c.now.Load(), 0).UTC() }
func (c *manualClock) advance(d time.Duration) { c.now.Add(int64(d / time.Second)) }

// fixedLoad responde sempre o mesmo número, como o Bitbucket nos segundos em que o pipeline que
// acabou de ser pedido ainda não aparece na lista.
type fixedLoad int

func (l fixedLoad) ActivePipelines(context.Context) (int, error) { return int(l), nil }

func start(t *testing.T, v *app.GateValve, id domain.PRID, run func() error) (bool, error) {
	t.Helper()
	return v.Start(context.Background(), id, func(context.Context) error { return run() })
}

func TestValveSpacesGatesOutBecauseTheListLags(t *testing.T) {
	clock := &manualClock{}
	valve := app.NewGateValve(fixedLoad(0), memory.NewLeases(clock), 1)
	noop := func() error { return nil }
	if started, err := start(t, valve, 1, noop); err != nil || !started {
		t.Fatalf("o primeiro gate deveria começar: %v %v", started, err)
	}
	if started, _ := start(t, valve, 2, noop); started {
		t.Fatal("o segundo gate começou antes de o primeiro aparecer na contagem")
	}
	clock.advance(31 * time.Second)
	if started, err := start(t, valve, 2, noop); err != nil || !started {
		t.Fatalf("passado o respiro, o segundo gate deveria começar: %v %v", started, err)
	}
}

func TestValveLetsOneWorkerThroughAtATime(t *testing.T) {
	valve := app.NewGateValve(fixedLoad(0), memory.NewLeases(&manualClock{}), 1)
	var gates atomic.Int32
	var wg sync.WaitGroup
	for id := range domain.PRID(16) {
		wg.Go(func() {
			if _, err := start(t, valve, id, func() error { gates.Add(1); return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := gates.Load(); got != 1 {
		t.Fatalf("16 workers ao mesmo tempo iniciaram %d gates, deveria ser 1", got)
	}
}

// Uma tentativa que não iniciou nada não pode gastar a vez dos outros.
func TestValveGivesTheTurnBackWhenNothingStarted(t *testing.T) {
	leases := memory.NewLeases(&manualClock{})
	if started, err := start(t, app.NewGateValve(fixedLoad(2), leases, 2), 1, func() error { return nil }); started || err != nil {
		t.Fatalf("sem vaga não deveria começar: %v %v", started, err)
	}
	failure := errors.New("o Bitbucket recusou")
	valve := app.NewGateValve(fixedLoad(0), leases, 2)
	if started, err := start(t, valve, 2, func() error { return failure }); started || !errors.Is(err, failure) {
		t.Fatalf("a falha deveria aparecer: %v %v", started, err)
	}
	if started, err := start(t, valve, 3, func() error { return nil }); err != nil || !started {
		t.Fatalf("a vez deveria estar livre: %v %v", started, err)
	}
}
