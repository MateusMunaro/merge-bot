package bitbucket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

func (c *Client) Merge(ctx context.Context, pr domain.PullRequest) (app.MergeResult, error) {
	body := map[string]any{
		"type":                "pullrequest",
		"merge_strategy":      "merge_commit",
		"close_source_branch": false,
		"message":             fmt.Sprintf("Merge do PR #%d: %s", pr.ID, pr.Title),
	}
	target := c.repoURL(c.pullRequestPath(pr.ID, "merge"), nil)
	resp, err := c.send(ctx, http.MethodPost, target, body)
	if err != nil {
		return app.MergeResult{}, err
	}
	defer resp.Body.Close()
	return interpretMerge(http.MethodPost, target, resp)
}

func interpretMerge(method, target string, resp *http.Response) (app.MergeResult, error) {
	switch {
	case resp.StatusCode == http.StatusOK:
		_, err := io.Copy(io.Discard, resp.Body)
		return app.MergeResult{Outcome: app.MergeCompleted}, err
	case resp.StatusCode == http.StatusAccepted:
		return app.MergeResult{Outcome: app.MergeAccepted, Detail: resp.Header.Get("Location")}, nil
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return rejection(statusError(method, target, resp)), nil
	default:
		return app.MergeResult{}, statusError(method, target, resp)
	}
}

func rejection(err error) app.MergeResult {
	var status *StatusError
	if !errors.As(err, &status) {
		return app.MergeResult{Outcome: app.MergeRejected, Detail: err.Error()}
	}
	if status.Code == http.StatusConflict || strings.Contains(strings.ToLower(status.Body), "conflict") {
		return app.MergeResult{Outcome: app.MergeConflict, Detail: status.Body}
	}
	return app.MergeResult{Outcome: app.MergeRejected, Detail: status.Body}
}

// Retarget não pede pipeline para o gate normal de PR: o Bitbucket inicia um sozinho na troca de
// destino (BCLOUD-17949), e um pedido a mais dobraria a carga. O gate custom ele não inicia. Esse
// começa antes da troca, para que nunca exista um instante em que o gate antigo libere o merge.
func (c *Client) Retarget(ctx context.Context, pr domain.PullRequest) error {
	if c.config.GateSelector != "" {
		if err := c.TriggerGate(ctx, pr); err != nil {
			return fmt.Errorf("iniciar o gate %q: %w", c.config.GateSelector, err)
		}
	}
	body := map[string]any{
		"title":       pr.Title,
		"destination": map[string]any{"branch": map[string]string{"name": pr.DestinationBranch}},
	}
	return c.call(ctx, http.MethodPut, c.repoURL(c.pullRequestPath(pr.ID, ""), nil), body, nil)
}

func (c *Client) TriggerGate(ctx context.Context, pr domain.PullRequest) error {
	return c.call(ctx, http.MethodPost, c.repoURL("pipelines/", nil), map[string]any{"target": c.gateTarget(pr)}, nil)
}

func (c *Client) gateTarget(pr domain.PullRequest) map[string]any {
	if c.config.GateSelector != "" {
		return map[string]any{
			"type":     "pipeline_ref_target",
			"ref_type": "branch",
			"ref_name": pr.SourceBranch,
			"selector": map[string]string{"type": "custom", "pattern": c.config.GateSelector},
		}
	}
	return map[string]any{
		"type":        "pipeline_pullrequest_target",
		"source":      pr.SourceBranch,
		"destination": pr.DestinationBranch,
		"pullrequest": map[string]string{"id": strconv.FormatInt(int64(pr.ID), 10)},
		"selector":    map[string]string{"type": "pull-requests", "pattern": "**"},
	}
}

func (c *Client) DeleteBranch(ctx context.Context, branch string) error {
	return c.call(ctx, http.MethodDelete, c.repoURL("refs/branches/"+branchPath(branch), nil), nil, nil)
}

func (c *Client) CreateComment(ctx context.Context, id domain.PRID, body string) (int64, error) {
	var created commentDTO
	err := c.call(ctx, http.MethodPost, c.repoURL(c.pullRequestPath(id, "comments"), nil), commentBody(body), &created)
	return created.ID, err
}

func (c *Client) EditComment(ctx context.Context, id domain.PRID, commentID int64, body string) error {
	path := c.pullRequestPath(id, "comments/"+strconv.FormatInt(commentID, 10))
	return c.call(ctx, http.MethodPut, c.repoURL(path, nil), commentBody(body), nil)
}

func commentBody(raw string) map[string]any {
	return map[string]any{"content": map[string]string{"raw": raw}}
}
