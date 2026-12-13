package workqueue

import (
	"sync"
	"time"
)

type Backoff[K comparable] struct {
	mu       sync.Mutex
	base     time.Duration
	max      time.Duration
	failures map[K]int
}

func NewBackoff[K comparable](base, max time.Duration) *Backoff[K] {
	return &Backoff[K]{base: base, max: max, failures: make(map[K]int)}
}

func (b *Backoff[K]) Next(key K) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	attempt := b.failures[key]
	b.failures[key] = attempt + 1
	delay := b.base
	for i := 0; i < attempt && delay < b.max; i++ {
		delay *= 2
	}
	return min(delay, b.max)
}

func (b *Backoff[K]) Forget(key K) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.failures, key)
}
