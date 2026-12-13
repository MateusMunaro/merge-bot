package app

import (
	"context"

	"github.com/makershub/mergebot/internal/domain"
)

type historyReader struct {
	PullRequestReader
	failures MergeFailureStore
}

func WithMergeHistory(reader PullRequestReader, failures MergeFailureStore) PullRequestReader {
	return &historyReader{PullRequestReader: reader, failures: failures}
}

func (r *historyReader) Snapshot(ctx context.Context, id domain.PRID) (domain.Snapshot, error) {
	snap, err := r.PullRequestReader.Snapshot(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	failure, found, err := r.failures.LastFailure(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	if found {
		snap.LastMergeFailure = &failure
	}
	return snap, nil
}
