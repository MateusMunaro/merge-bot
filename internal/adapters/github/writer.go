package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

func (c *Client) Merge(ctx context.Context, pr domain.PullRequest) (app.MergeResult, error) {
	input := map[string]string{"sha": string(pr.HeadSHA), "merge_method": c.config.MergeMethod}
	var reply struct {
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	_, err := c.call(ctx, http.MethodPut, c.pullURL(pr.ID)+"/merge", input, &reply)
	if err == nil {
		if reply.Merged {
			return app.MergeResult{Outcome: app.MergeCompleted}, nil
		}
		return app.MergeResult{Outcome: app.MergeRejected, Detail: reply.Message}, nil
	}
	var status *statusError
	if !errors.As(err, &status) {
		return app.MergeResult{}, err
	}
	switch status.Code {
	case http.StatusConflict:
		// The expected head no longer matches. Re-read the PR without recording a merge failure.
		return app.MergeResult{}, app.ErrRetryLater
	case http.StatusMethodNotAllowed, http.StatusUnprocessableEntity:
		outcome := app.MergeRejected
		if strings.Contains(strings.ToLower(status.Message), "conflict") {
			outcome = app.MergeConflict
		}
		return app.MergeResult{Outcome: outcome, Detail: status.Message}, nil
	default:
		return app.MergeResult{}, err
	}
}

func (c *Client) Retarget(ctx context.Context, pr domain.PullRequest) error {
	_, err := c.call(ctx, http.MethodPatch, c.pullURL(pr.ID), map[string]string{"base": pr.DestinationBranch}, nil)
	return err
}

// TriggerGate does nothing: updating the base generates a pull_request.edited event for the
// repository's workflow.
func (c *Client) TriggerGate(context.Context, domain.PullRequest) error {
	return nil
}

func (c *Client) DeleteBranch(ctx context.Context, branch string) error {
	_, err := c.call(ctx, http.MethodDelete, c.repoURL+"/git/refs/heads/"+url.PathEscape(branch), nil, nil)
	return err
}

func (c *Client) CreateComment(ctx context.Context, id domain.PRID, body string) (int64, error) {
	endpoint := c.repoURL + "/issues/" + strconv.FormatInt(int64(id), 10) + "/comments"
	var comment struct {
		ID int64 `json:"id"`
	}
	_, err := c.call(ctx, http.MethodPost, endpoint, map[string]string{"body": body}, &comment)
	return comment.ID, err
}

func (c *Client) EditComment(ctx context.Context, _ domain.PRID, commentID int64, body string) error {
	endpoint := c.repoURL + "/issues/comments/" + strconv.FormatInt(commentID, 10)
	_, err := c.call(ctx, http.MethodPatch, endpoint, map[string]string{"body": body}, nil)
	return err
}
