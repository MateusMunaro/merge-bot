package bitbucket

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/makershub/mergebot/internal/domain"
)

func (c *Client) pullRequestPath(id domain.PRID, suffix string) string {
	path := "pullrequests/" + strconv.FormatInt(int64(id), 10)
	if suffix != "" {
		path += "/" + suffix
	}
	return path
}

func (c *Client) Snapshot(ctx context.Context, id domain.PRID) (domain.Snapshot, error) {
	var pr pullRequestDTO
	if err := c.call(ctx, http.MethodGet, c.repoURL(c.pullRequestPath(id, ""), nil), nil, &pr); err != nil {
		return domain.Snapshot{}, err
	}
	snap := domain.Snapshot{PullRequest: pr.toDomain(), Participants: pr.participants()}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return c.loadActivity(gctx, &snap) })
	g.Go(func() error { return c.loadTasks(gctx, &snap) })
	g.Go(func() error { return c.loadDiffstat(gctx, &snap) })
	g.Go(func() error { return c.loadPipeline(gctx, &snap) })
	if err := g.Wait(); err != nil {
		return domain.Snapshot{}, fmt.Errorf("montar o retrato do PR #%d: %w", id, err)
	}
	return snap, nil
}

func (c *Client) loadActivity(ctx context.Context, snap *domain.Snapshot) error {
	query := url.Values{"pagelen": {"50"}}
	entries, err := collect[activityDTO](ctx, c, c.repoURL(c.pullRequestPath(snap.PullRequest.ID, "activity"), query))
	if err != nil {
		return err
	}
	snap.HeadPushedAt = headPushedAt(entries, snap.PullRequest.HeadSHA)
	snap.Approvals = approvals(entries)
	return nil
}

func headPushedAt(entries []activityDTO, head domain.SHA) time.Time {
	var earliest time.Time
	for _, e := range entries {
		if e.Update == nil || !domain.SHA(e.Update.Source.Commit.Hash).Matches(head) {
			continue
		}
		if earliest.IsZero() || e.Update.Date.Before(earliest) {
			earliest = e.Update.Date
		}
	}
	return earliest
}

func approvals(entries []activityDTO) []domain.Approval {
	out := make([]domain.Approval, 0)
	for _, e := range entries {
		if e.Approval != nil {
			out = append(out, domain.Approval{User: domain.UserID(e.Approval.User.UUID), At: e.Approval.Date})
		}
	}
	return out
}

func (c *Client) loadTasks(ctx context.Context, snap *domain.Snapshot) error {
	const unresolved = "UNRESOLVED"
	tasks, err := collect[taskDTO](ctx, c, c.repoURL(c.pullRequestPath(snap.PullRequest.ID, "tasks"), url.Values{"pagelen": {"100"}}))
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.State == unresolved {
			snap.OpenTasks++
		}
	}
	return nil
}

func (c *Client) loadDiffstat(ctx context.Context, snap *domain.Snapshot) error {
	entries, err := collect[diffstatDTO](ctx, c, c.repoURL(c.pullRequestPath(snap.PullRequest.ID, "diffstat"), url.Values{"pagelen": {"500"}}))
	if err != nil {
		return err
	}
	seen := make(map[string]struct{})
	for _, e := range entries {
		for _, p := range []string{pathOf(e.Old), pathOf(e.New)} {
			if _, dup := seen[p]; p != "" && !dup {
				seen[p] = struct{}{}
				snap.ChangedPaths = append(snap.ChangedPaths, p)
			}
		}
	}
	return nil
}

func pathOf(side *struct {
	Path string `json:"path"`
}) string {
	if side == nil {
		return ""
	}
	return side.Path
}

func (c *Client) loadPipeline(ctx context.Context, snap *domain.Snapshot) error {
	query := url.Values{"sort": {"-created_on"}, "pagelen": {"50"}}
	var p page[pipelineDTO]
	if err := c.call(ctx, http.MethodGet, c.repoURL("pipelines/", query), nil, &p); err != nil {
		return err
	}
	gate, found := latestGate(p.Values, snap.PullRequest)
	if !found {
		return nil
	}
	pipeline, err := c.toPipeline(ctx, gate)
	snap.Pipeline = &pipeline
	return err
}

func latestGate(pipelines []pipelineDTO, pr domain.PullRequest) (pipelineDTO, bool) {
	var latest *pipelineDTO
	for i := range pipelines {
		dto := pipelines[i]
		if !belongsTo(dto, pr) {
			continue
		}
		if domain.SHA(dto.Target.Commit.Hash).Matches(pr.HeadSHA) {
			return dto, true
		}
		if latest == nil {
			latest = &pipelines[i]
		}
	}
	if latest == nil {
		return pipelineDTO{}, false
	}
	return *latest, true
}

func belongsTo(dto pipelineDTO, pr domain.PullRequest) bool {
	if dto.Target.PullRequest != nil {
		return domain.PRID(dto.Target.PullRequest.ID) == pr.ID
	}
	return dto.Target.RefName == pr.SourceBranch
}

func (c *Client) toPipeline(ctx context.Context, dto pipelineDTO) (domain.Pipeline, error) {
	pipeline := domain.Pipeline{CommitSHA: domain.SHA(dto.Target.Commit.Hash), Status: pipelineStatus(dto.State)}
	if pipeline.Status != domain.PipelineFailed {
		return pipeline, nil
	}
	step, err := c.failedStep(ctx, dto.UUID)
	pipeline.FailedStep = step
	return pipeline, err
}

func pipelineStatus(state stateDTO) domain.PipelineStatus {
	switch state.Name {
	case "PENDING":
		return domain.PipelinePending
	case "COMPLETED":
		switch state.resultName() {
		case "SUCCESSFUL":
			return domain.PipelineSuccessful
		case "STOPPED":
			return domain.PipelineStopped
		default:
			return domain.PipelineFailed
		}
	default:
		return domain.PipelineRunning
	}
}

func (c *Client) failedStep(ctx context.Context, pipelineUUID string) (string, error) {
	steps, err := collect[stepDTO](ctx, c, c.repoURL("pipelines/"+url.PathEscape(pipelineUUID)+"/steps/", nil))
	if err != nil {
		return "", err
	}
	for _, s := range steps {
		if result := s.State.resultName(); result == "FAILED" || result == "ERROR" {
			return s.Name, nil
		}
	}
	return "", nil
}

func (c *Client) OpenPullRequests(ctx context.Context) ([]domain.PullRequest, error) {
	query := url.Values{"state": {string(domain.PRStateOpen)}, "pagelen": {"50"}}
	dtos, err := collect[pullRequestDTO](ctx, c, c.repoURL("pullrequests", query))
	if err != nil {
		return nil, err
	}
	prs := make([]domain.PullRequest, 0, len(dtos))
	for _, dto := range dtos {
		prs = append(prs, dto.toDomain())
	}
	return prs, nil
}

func (c *Client) MergedPullRequestFrom(ctx context.Context, sourceBranch string) (domain.PullRequest, bool, error) {
	query := url.Values{
		"state":   {string(domain.PRStateMerged)},
		"q":       {fmt.Sprintf("source.branch.name=%q", sourceBranch)},
		"sort":    {"-updated_on"},
		"pagelen": {"1"},
	}
	var p page[pullRequestDTO]
	if err := c.call(ctx, http.MethodGet, c.repoURL("pullrequests", query), nil, &p); err != nil {
		return domain.PullRequest{}, false, err
	}
	if len(p.Values) == 0 {
		return domain.PullRequest{}, false, nil
	}
	return p.Values[0].toDomain(), true, nil
}
