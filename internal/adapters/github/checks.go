package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type checkRun struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Head       string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	StartedAt  time.Time `json:"started_at"`
	App        struct {
		Slug string `json:"slug"`
	} `json:"app"`
	Suite struct {
		ID int64 `json:"id"`
	} `json:"check_suite"`
	Pulls []struct {
		Number domain.PRID `json:"number"`
	} `json:"pull_requests"`
}

func (r checkRun) associatedWith(id domain.PRID) bool {
	for _, pr := range r.Pulls {
		if pr.Number == id {
			return true
		}
	}
	return len(r.Pulls) == 0
}

func (c *Client) pipeline(ctx context.Context, pr domain.PullRequest, baseChanged time.Time) (*domain.Pipeline, error) {
	var eligibleSuites map[int64]bool
	if !baseChanged.IsZero() {
		if c.config.CheckApp != "github-actions" {
			return &domain.Pipeline{CommitSHA: pr.HeadSHA, Status: domain.PipelinePending}, nil
		}
		var err error
		eligibleSuites, err = c.workflowSuites(ctx, pr, baseChanged)
		if err != nil {
			return nil, err
		}
	}
	endpoint := c.repoURL + "/commits/" + url.PathEscape(string(pr.HeadSHA)) + "/check-runs"
	latest := make(map[string]checkRun, len(c.config.RequiredChecks))
	for _, name := range c.config.RequiredChecks {
		query := url.Values{"filter": {"all"}, "check_name": {name}}
		runs, err := collect(query, func(suffix string) ([]checkRun, http.Header, error) {
			var page struct {
				Runs []checkRun `json:"check_runs"`
			}
			headers, err := c.call(ctx, http.MethodGet, endpoint+suffix, nil, &page)
			return page.Runs, headers, err
		})
		if err != nil {
			return nil, err
		}
		for _, run := range runs {
			if run.ID > latest[name].ID && run.Name == name && run.App.Slug == c.config.CheckApp &&
				strings.EqualFold(run.Head, string(pr.HeadSHA)) && run.associatedWith(pr.ID) &&
				(eligibleSuites == nil || eligibleSuites[run.Suite.ID]) {
				latest[name] = run
			}
		}
	}
	return requiredPipeline(pr.HeadSHA, baseChanged, c.config.RequiredChecks, latest), nil
}

type workflowRun struct {
	SuiteID   int64     `json:"check_suite_id"`
	CreatedAt time.Time `json:"created_at"`
	Event     string    `json:"event"`
	Head      string    `json:"head_sha"`
	Pulls     []struct {
		Number domain.PRID `json:"number"`
		Base   branch      `json:"base"`
	} `json:"pull_requests"`
}

func (c *Client) workflowSuites(ctx context.Context, pr domain.PullRequest, baseChanged time.Time) (map[int64]bool, error) {
	query := url.Values{
		"event": {"pull_request"}, "head_sha": {string(pr.HeadSHA)},
		"created": {">=" + baseChanged.UTC().Format(time.RFC3339)},
	}
	runs, err := collect(query, func(suffix string) ([]workflowRun, http.Header, error) {
		var page struct {
			Runs []workflowRun `json:"workflow_runs"`
		}
		headers, err := c.call(ctx, http.MethodGet, c.repoURL+"/actions/runs"+suffix, nil, &page)
		return page.Runs, headers, err
	})
	if err != nil {
		return nil, err
	}
	suites := make(map[int64]bool)
	for _, run := range runs {
		if run.SuiteID == 0 || run.Event != "pull_request" || !run.CreatedAt.After(baseChanged) ||
			!strings.EqualFold(run.Head, string(pr.HeadSHA)) {
			continue
		}
		for _, pull := range run.Pulls {
			if pull.Number == pr.ID && pull.Base.Ref == pr.DestinationBranch {
				suites[run.SuiteID] = true
			}
		}
	}
	return suites, nil
}

func requiredPipeline(head domain.SHA, baseChanged time.Time, names []string, latest map[string]checkRun) *domain.Pipeline {
	result := &domain.Pipeline{CommitSHA: head, Status: domain.PipelineSuccessful}
	for _, name := range names {
		run, found := latest[name]
		switch {
		case !found || !run.StartedAt.After(baseChanged):
			result.Status = domain.PipelinePending
		case run.Status != "completed":
			result.Status = domain.PipelinePending
		case run.Conclusion != "success":
			result.Status = domain.PipelineFailed
			result.FailedStep = name
			return result
		}
	}
	return result
}

const discussionsQuery = `
query($owner: String!, $repo: String!, $number: Int!, $after: String) {
  repository(owner: $owner, name: $repo) {
    pullRequest(number: $number) {
      headRefOid
      baseRefName
      timelineItems(last: 1, itemTypes: [BASE_REF_CHANGED_EVENT, AUTOMATIC_BASE_CHANGE_SUCCEEDED_EVENT]) {
        nodes {
          ... on BaseRefChangedEvent { createdAt base: currentRefName }
          ... on AutomaticBaseChangeSucceededEvent { createdAt base: newBase }
        }
      }
      reviewThreads(first: 100, after: $after) {
        nodes { isResolved }
        pageInfo { hasNextPage endCursor }
      }
    }
  }
}`

type discussionData struct {
	Head   string `json:"headRefOid"`
	Base   string `json:"baseRefName"`
	Events struct {
		Nodes []struct {
			At   time.Time `json:"createdAt"`
			Base string    `json:"base"`
		} `json:"nodes"`
	} `json:"timelineItems"`
	Threads struct {
		Nodes []struct {
			Resolved bool `json:"isResolved"`
		} `json:"nodes"`
		Page struct {
			More   bool   `json:"hasNextPage"`
			Cursor string `json:"endCursor"`
		} `json:"pageInfo"`
	} `json:"reviewThreads"`
}

func (c *Client) discussions(ctx context.Context, pr domain.PullRequest) (int, time.Time, error) {
	var cursor *string
	var changedAt time.Time
	var unresolved int
	for {
		data, err := c.discussionPage(ctx, pr.ID, cursor)
		if err != nil {
			return 0, time.Time{}, err
		}
		if !strings.EqualFold(data.Head, string(pr.HeadSHA)) || data.Base != pr.DestinationBranch {
			return 0, time.Time{}, fmt.Errorf("o topo ou destino do PR #%d mudou durante a avaliação", pr.ID)
		}
		for _, event := range data.Events.Nodes {
			if event.Base != pr.DestinationBranch || event.At.IsZero() {
				return 0, time.Time{}, fmt.Errorf("histórico de troca de destino incoerente no PR #%d", pr.ID)
			}
			changedAt = event.At
		}
		for _, thread := range data.Threads.Nodes {
			if !thread.Resolved {
				unresolved++
			}
		}
		if !data.Threads.Page.More {
			return unresolved, changedAt, nil
		}
		next := data.Threads.Page.Cursor
		if next == "" || (cursor != nil && next == *cursor) {
			return 0, time.Time{}, fmt.Errorf("GitHub GraphQL não avançou a paginação do PR #%d", pr.ID)
		}
		cursor = &next
	}
}

func (c *Client) discussionPage(ctx context.Context, id domain.PRID, cursor *string) (*discussionData, error) {
	input := map[string]any{
		"query": discussionsQuery,
		"variables": map[string]any{
			"owner": c.owner, "repo": c.repo, "number": id, "after": cursor,
		},
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequest *discussionData `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if _, err := c.call(ctx, http.MethodPost, c.baseURL+"/graphql", input, &response); err != nil {
		return nil, err
	}
	if len(response.Errors) > 0 {
		return nil, fmt.Errorf("GitHub GraphQL: %s", response.Errors[0].Message)
	}
	if response.Data.Repository.PullRequest == nil {
		return nil, fmt.Errorf("GitHub GraphQL não retornou o PR #%d", id)
	}
	return response.Data.Repository.PullRequest, nil
}
