package workqueue

import (
	"context"
	"log/slog"
	"sync"
)

type Handler[K comparable] func(ctx context.Context, key K) error

type PoolConfig struct {
	Workers     int
	IsTransient func(error) bool
}

type Pool[K comparable] struct {
	queue   *Queue[K]
	handle  Handler[K]
	backoff *Backoff[K]
	config  PoolConfig
	logger  *slog.Logger
}

func NewPool[K comparable](queue *Queue[K], handle Handler[K], backoff *Backoff[K], config PoolConfig, logger *slog.Logger) *Pool[K] {
	if config.Workers < 1 {
		config.Workers = 1
	}
	if config.IsTransient == nil {
		config.IsTransient = func(error) bool { return false }
	}
	return &Pool[K]{queue: queue, handle: handle, backoff: backoff, config: config, logger: logger}
}

func (p *Pool[K]) Run(ctx context.Context) error {
	stop := context.AfterFunc(ctx, p.queue.ShutDown)
	defer stop()
	var wg sync.WaitGroup
	for range p.config.Workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.work(ctx)
		}()
	}
	wg.Wait()
	return nil
}

func (p *Pool[K]) work(ctx context.Context) {
	for {
		key, ok := p.queue.Get()
		if !ok {
			return
		}
		p.process(ctx, key)
	}
}

func (p *Pool[K]) process(ctx context.Context, key K) {
	defer p.queue.Done(key)
	err := p.handle(ctx, key)
	if err == nil {
		p.backoff.Forget(key)
		return
	}
	if ctx.Err() != nil {
		return
	}
	delay := p.backoff.Next(key)
	if p.config.IsTransient(err) {
		p.logger.DebugContext(ctx, "item reenfileirado", "key", key, "delay", delay, "reason", err)
	} else {
		p.logger.WarnContext(ctx, "falha ao processar item", "key", key, "delay", delay, "error", err)
	}
	p.queue.AddAfter(key, delay)
}
