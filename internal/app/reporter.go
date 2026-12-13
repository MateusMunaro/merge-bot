package app

import (
	"context"
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

type Reporter interface {
	Report(ctx context.Context, record DecisionRecord) error
}

type SilentReporter struct{}

func (SilentReporter) Report(context.Context, DecisionRecord) error { return nil }

type CommentReporter struct {
	commenter Commenter
	store     CommentStore
	renderer  CommentRenderer
}

func NewCommentReporter(commenter Commenter, store CommentStore, renderer CommentRenderer) *CommentReporter {
	return &CommentReporter{commenter: commenter, store: store, renderer: renderer}
}

func (r *CommentReporter) Report(ctx context.Context, record DecisionRecord) error {
	if !worthReporting(record) {
		return nil
	}
	id := record.Decision.PullRequest.ID
	body := r.renderer.Render(record)
	hash := digest(body)
	stored, found, err := r.store.FindComment(ctx, id)
	if err != nil {
		return err
	}
	if found && stored.BodyHash == hash {
		return nil
	}
	commentID, err := r.publish(ctx, id, stored, found, body)
	if err != nil {
		return fmt.Errorf("comentar no PR #%d: %w", id, err)
	}
	return r.store.SaveComment(ctx, StoredComment{PR: id, CommentID: commentID, BodyHash: hash})
}

func (r *CommentReporter) publish(ctx context.Context, id domain.PRID, stored StoredComment, found bool, body string) (int64, error) {
	if found {
		return stored.CommentID, r.commenter.EditComment(ctx, id, stored.CommentID, body)
	}
	return r.commenter.CreateComment(ctx, id, body)
}

func worthReporting(record DecisionRecord) bool {
	if record.Result == ResultRetargeted {
		return true
	}
	return record.Decision.PullRequest.IsOpen() && record.Decision.State != domain.StateIgnored ||
		record.Result == ResultMerged
}
