package workqueue

import (
	"sync"
	"time"
)

type Queue[K comparable] struct {
	mu         sync.Mutex
	cond       *sync.Cond
	items      []K
	dirty      map[K]struct{}
	processing map[K]struct{}
	shutdown   bool
}

func New[K comparable]() *Queue[K] {
	q := &Queue[K]{
		dirty:      make(map[K]struct{}),
		processing: make(map[K]struct{}),
	}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *Queue[K]) Add(key K) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.shutdown {
		return
	}
	if _, queued := q.dirty[key]; queued {
		return
	}
	q.dirty[key] = struct{}{}
	if _, busy := q.processing[key]; busy {
		return
	}
	q.items = append(q.items, key)
	q.cond.Signal()
}

func (q *Queue[K]) AddAfter(key K, delay time.Duration) {
	if delay <= 0 {
		q.Add(key)
		return
	}
	time.AfterFunc(delay, func() { q.Add(key) })
}

func (q *Queue[K]) Get() (K, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && !q.shutdown {
		q.cond.Wait()
	}
	var zero K
	if len(q.items) == 0 {
		return zero, false
	}
	key := q.items[0]
	q.items[0] = zero
	q.items = q.items[1:]
	q.processing[key] = struct{}{}
	delete(q.dirty, key)
	return key, true
}

func (q *Queue[K]) Done(key K) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.processing, key)
	if _, requeued := q.dirty[key]; requeued && !q.shutdown {
		q.items = append(q.items, key)
		q.cond.Signal()
	}
}

func (q *Queue[K]) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *Queue[K]) ShutDown() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.shutdown = true
	q.cond.Broadcast()
}
