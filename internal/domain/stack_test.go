package domain_test

import (
	"slices"
	"testing"

	"github.com/makershub/mergebot/internal/domain"
)

func open(id domain.PRID, source, destination string) domain.PullRequest {
	return domain.PullRequest{ID: id, State: domain.PRStateOpen, SourceBranch: source, DestinationBranch: destination}
}

func withHead(pr domain.PullRequest, head domain.SHA) domain.PullRequest {
	pr.HeadSHA = head
	return pr
}

func ids(prs []domain.PullRequest) []domain.PRID {
	out := make([]domain.PRID, 0, len(prs))
	for _, pr := range prs {
		out = append(out, pr.ID)
	}
	return out
}

func assertPRs(t *testing.T, got, want []domain.PRID) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("esperava %v, veio %v", want, got)
	}
}

func TestChildrenAreOnlyDirectOpenAndOrdered(t *testing.T) {
	draft := open(6, "f", "a")
	draft.Draft = true
	fork := open(7, "g", "a")
	fork.StackExcluded = true
	children := domain.Children("a", []domain.PullRequest{
		open(4, "d", "a"), open(3, "c", "b"), open(2, "b", "a"),
		{ID: 5, State: domain.PRStateDeclined, SourceBranch: "e", DestinationBranch: "a"}, draft, fork,
	})
	assertPRs(t, ids(children), []domain.PRID{2, 4})
}

func TestActionableSkipsDraftsAndChildrenOfOpenParents(t *testing.T) {
	draft := open(5, "e", "dev")
	draft.Draft = true
	assertPRs(t, ids(domain.Actionable([]domain.PullRequest{
		open(4, "d", "branch-de-pai-que-entrou"), open(3, "c", "b"), open(2, "b", "a"), open(1, "a", "dev"), draft,
	}, "dev")), []domain.PRID{1, 4})
}

func TestCarriedFindsOpenPullRequestsInsideThisOne(t *testing.T) {
	const parentHead, ownHead, childHead = "aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"
	pr := withHead(open(2, "b", "dev"), ownHead)
	commits := []domain.SHA{"bbbbbbbbbbbbbbbbbbbb", "aaaaaaaaaaaaaaaaaaaa", "cccccccccccccccccccc"}
	assertPRs(t, domain.Carried(pr, commits, []domain.PullRequest{
		pr,
		withHead(open(1, "a", "dev"), parentHead),
		withHead(open(3, "c", "b"), childHead),
		withHead(open(4, "b", "main"), ownHead),
		withHead(open(5, "x", "dev"), "dddddddddddd"),
		open(6, "sem-topo", "dev"),
	}), []domain.PRID{1})
}
