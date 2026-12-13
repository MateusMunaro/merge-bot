package casestudy_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/adapters/bitbucket"
	"github.com/makershub/mergebot/internal/adapters/memory"
	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
	"github.com/makershub/mergebot/internal/fakebitbucket"
)

const targetBranch = "dev"

type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type discardQueue struct{}

func (discardQueue) Add(domain.PRID) {}

type bench struct {
	t          *testing.T
	fake       *fakebitbucket.Server
	client     *bitbucket.Client
	reconciler *app.Reconciler
	pending    *memory.PendingMerges
	decisions  *memory.Decisions
	leases     *memory.Leases
	clock      *stepClock
}

func newBench(t *testing.T, scenario string, mode app.Mode) *bench {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clock := &stepClock{now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
	fake := fakebitbucket.New(fakebitbucket.SilentEmitter{}, logger, fakebitbucket.WithClock(clock.Now))
	fake.Load(loadScenario(t, scenario))
	server := httptest.NewServer(fake.Handler())
	t.Cleanup(server.Close)
	client := bitbucket.NewClient(bitbucket.Config{
		BaseURL: server.URL + "/2.0", Workspace: "makershub", Repository: "fazhub", Token: "t", Timeout: 5 * time.Second,
	})
	policy, err := rules.DefaultPolicy(rules.Config{TargetBranch: targetBranch, SensitivePatterns: rules.DefaultSensitivePatterns})
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{
		t: t, fake: fake, client: client, clock: clock,
		pending:   memory.NewPendingMerges(),
		decisions: memory.NewDecisions(),
		leases:    memory.NewLeases(clock),
	}
	b.reconciler = app.Assemble(app.Components{
		Reader: client, Writer: client, Commenter: client,
		Leases: b.leases, Pending: b.pending, Failures: memory.NewMergeFailures(),
		Recorder: b.decisions, Comments: memory.NewComments(),
		Queue: discardQueue{}, Clock: clock,
	}, app.Settings{
		Mode: mode, Policy: policy, TargetBranch: targetBranch, LeaseTTL: 10 * time.Minute, PendingTimeout: 15 * time.Minute,
	}, logger)
	return b
}

func loadScenario(t *testing.T, name string) fakebitbucket.Scenario {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "scenarios", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var scenario fakebitbucket.Scenario
	if err := json.Unmarshal(raw, &scenario); err != nil {
		t.Fatal(err)
	}
	return scenario
}

func (b *bench) run(rounds int) {
	b.t.Helper()
	ctx := context.Background()
	for range rounds {
		for _, id := range b.sweepIDs(ctx) {
			if err := b.reconciler.Reconcile(ctx, id); err != nil && !errors.Is(err, app.ErrRetryLater) {
				b.t.Fatalf("reconciliar PR #%d: %v", id, err)
			}
		}
		b.clock.advance(time.Minute)
	}
}

func (b *bench) sweepIDs(ctx context.Context) []domain.PRID {
	b.t.Helper()
	open, err := b.client.OpenPullRequests(ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	pending, err := b.pending.ListPending(ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	ids := make([]domain.PRID, 0, len(open)+len(pending))
	for _, pr := range open {
		ids = append(ids, pr.ID)
	}
	for _, p := range pending {
		if !slices.Contains(ids, p.PR) {
			ids = append(ids, p.PR)
		}
	}
	slices.Sort(ids)
	return ids
}

func (b *bench) state() fakebitbucket.State {
	return b.fake.State()
}

func writesOf(state fakebitbucket.State, kind string) []int64 {
	ids := make([]int64, 0)
	for _, w := range state.Writes {
		if w.Kind == kind {
			ids = append(ids, w.PR)
		}
	}
	return ids
}

func branchesDeleted(state fakebitbucket.State) []string {
	branches := make([]string, 0)
	for _, w := range state.Writes {
		if w.Kind == "delete-branch" {
			branches = append(branches, w.Branch)
		}
	}
	return branches
}

func commentOn(state fakebitbucket.State, pr int64) string {
	for _, c := range state.Comments {
		if c.PR == pr {
			return c.Body
		}
	}
	return ""
}

func (b *bench) results(pr domain.PRID) []app.Result {
	results := make([]app.Result, 0)
	for _, r := range b.decisions.Records() {
		if r.Decision.PullRequest.ID == pr {
			results = append(results, r.Result)
		}
	}
	return results
}
