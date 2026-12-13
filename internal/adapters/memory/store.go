package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

type Leases struct {
	mu     sync.Mutex
	clock  app.Clock
	next   int64
	leases map[string]leaseEntry
}

type leaseEntry struct {
	lease     app.Lease
	expiresAt time.Time
}

func NewLeases(clock app.Clock) *Leases {
	return &Leases{clock: clock, leases: make(map[string]leaseEntry)}
}

func (l *Leases) Acquire(_ context.Context, branch, holder string, ttl time.Duration) (app.Lease, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if current, taken := l.leases[branch]; taken && current.expiresAt.After(now) && current.lease.Holder != holder {
		return app.Lease{}, false, nil
	}
	l.next++
	lease := app.Lease{Branch: branch, Holder: holder, Token: l.next}
	l.leases[branch] = leaseEntry{lease: lease, expiresAt: now.Add(ttl)}
	return lease, true, nil
}

func (l *Leases) Release(_ context.Context, lease app.Lease) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if current, ok := l.leases[lease.Branch]; ok && current.lease.Token == lease.Token {
		delete(l.leases, lease.Branch)
	}
	return nil
}

func (l *Leases) Held(branch string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.leases[branch]
	return ok
}

type PendingMerges struct {
	mu      sync.Mutex
	pending map[domain.PRID]app.PendingMerge
}

func NewPendingMerges() *PendingMerges {
	return &PendingMerges{pending: make(map[domain.PRID]app.PendingMerge)}
}

func (s *PendingMerges) SavePending(_ context.Context, p app.PendingMerge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[p.PR] = p
	return nil
}

func (s *PendingMerges) FindPending(_ context.Context, id domain.PRID) (app.PendingMerge, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[id]
	return p, ok, nil
}

func (s *PendingMerges) DeletePending(_ context.Context, id domain.PRID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, id)
	return nil
}

func (s *PendingMerges) ListPending(context.Context) ([]app.PendingMerge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]app.PendingMerge, 0, len(s.pending))
	for _, p := range s.pending {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].PR < list[j].PR })
	return list, nil
}

type MergeFailures struct {
	mu       sync.Mutex
	failures map[domain.PRID]domain.MergeFailure
}

func NewMergeFailures() *MergeFailures {
	return &MergeFailures{failures: make(map[domain.PRID]domain.MergeFailure)}
}

func (m *MergeFailures) LastFailure(_ context.Context, id domain.PRID) (domain.MergeFailure, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	failure, ok := m.failures[id]
	return failure, ok, nil
}

func (m *MergeFailures) RecordFailure(_ context.Context, id domain.PRID, failure domain.MergeFailure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures[id] = failure
	return nil
}

type Decisions struct {
	mu      sync.Mutex
	records []app.DecisionRecord
}

func NewDecisions() *Decisions {
	return &Decisions{}
}

func (d *Decisions) Record(_ context.Context, record app.DecisionRecord) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.records = append(d.records, record)
	return nil
}

func (d *Decisions) Records() []app.DecisionRecord {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]app.DecisionRecord(nil), d.records...)
}

type Comments struct {
	mu       sync.Mutex
	comments map[domain.PRID]app.StoredComment
}

func NewComments() *Comments {
	return &Comments{comments: make(map[domain.PRID]app.StoredComment)}
}

func (c *Comments) FindComment(_ context.Context, id domain.PRID) (app.StoredComment, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, ok := c.comments[id]
	return stored, ok, nil
}

func (c *Comments) SaveComment(_ context.Context, stored app.StoredComment) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.comments[stored.PR] = stored
	return nil
}

type Deliveries struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func NewDeliveries() *Deliveries {
	return &Deliveries{seen: make(map[string]struct{})}
}

func (d *Deliveries) Register(_ context.Context, deliveryID string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[deliveryID]; ok {
		return false, nil
	}
	d.seen[deliveryID] = struct{}{}
	return true, nil
}
