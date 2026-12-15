package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/makershub/mergebot/internal/domain"
)

type user struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"`
}

func (u user) domainID() domain.UserID {
	return domain.UserID(strconv.FormatInt(u.ID, 10))
}

type branch struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo struct {
		Name string `json:"full_name"`
	} `json:"repo"`
}

type pullRequest struct {
	Number         domain.PRID `json:"number"`
	Title          string      `json:"title"`
	State          string      `json:"state"`
	Merged         bool        `json:"merged"`
	MergedAt       time.Time   `json:"merged_at"`
	Draft          bool        `json:"draft"`
	ChangedFiles   int         `json:"changed_files"`
	User           user        `json:"user"`
	Head           branch      `json:"head"`
	Base           branch      `json:"base"`
	Reviewers      []user      `json:"requested_reviewers"`
	RequestedTeams []struct {
		Slug string `json:"slug"`
	} `json:"requested_teams"`
}

func (c *Client) toDomain(pr pullRequest) domain.PullRequest {
	state := domain.PRStateDeclined
	switch {
	case pr.Merged || !pr.MergedAt.IsZero():
		state = domain.PRStateMerged
	case pr.State == "open":
		state = domain.PRStateOpen
	}
	return domain.PullRequest{
		ID: pr.Number, Title: pr.Title, State: state, Author: pr.User.domainID(),
		SourceBranch: pr.Head.Ref, DestinationBranch: pr.Base.Ref, HeadSHA: domain.SHA(pr.Head.SHA),
		Draft: pr.Draft, StackExcluded: !strings.EqualFold(pr.Head.Repo.Name, c.config.Repository),
	}
}

func (c *Client) pullURL(id domain.PRID) string {
	return c.repoURL + "/pulls/" + strconv.FormatInt(int64(id), 10)
}

func (c *Client) Snapshot(ctx context.Context, id domain.PRID) (domain.Snapshot, error) {
	var data pullRequest
	if _, err := c.call(ctx, http.MethodGet, c.pullURL(id), nil, &data); err != nil {
		return domain.Snapshot{}, err
	}
	if data.Number != id {
		return domain.Snapshot{}, fmt.Errorf("GitHub retornou um número inesperado para o PR #%d", id)
	}
	pr := c.toDomain(data)
	snap := domain.Snapshot{PullRequest: pr, RequireApprovalOnHead: true}
	if !pr.IsOpen() || pr.Draft {
		return snap, nil
	}

	g, work := errgroup.WithContext(ctx)
	g.Go(func() error {
		paths, err := c.changedPaths(work, data)
		snap.ChangedPaths = paths
		return err
	})
	g.Go(func() error {
		reviews, err := list[review](work, c, c.pullURL(id)+"/reviews", url.Values{})
		if err == nil {
			snap.Participants, snap.Approvals = reviewState(data, reviews)
		}
		return err
	})
	g.Go(func() error {
		unresolved, baseChanged, err := c.discussions(work, pr)
		if err != nil {
			return err
		}
		snap.OpenTasks = unresolved
		snap.Pipeline, err = c.pipeline(work, pr, baseChanged)
		return err
	})
	if err := g.Wait(); err != nil {
		return domain.Snapshot{}, fmt.Errorf("montar o retrato do PR #%d no GitHub: %w", id, err)
	}
	return snap, nil
}

func (c *Client) changedPaths(ctx context.Context, pr pullRequest) ([]string, error) {
	// GitHub limits the file listing to 3000 entries.
	if pr.ChangedFiles > 3000 {
		return nil, fmt.Errorf("PR #%d excede o limite do GitHub para revisar todos os arquivos", pr.Number)
	}
	type changedFile struct {
		Name     string `json:"filename"`
		Previous string `json:"previous_filename"`
	}
	files, err := list[changedFile](ctx, c, c.pullURL(pr.Number)+"/files", url.Values{})
	if err != nil {
		return nil, err
	}
	if len(files) != pr.ChangedFiles {
		return nil, fmt.Errorf("a lista de arquivos do PR #%d mudou durante a avaliação", pr.Number)
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Name)
		if file.Previous != "" {
			paths = append(paths, file.Previous)
		}
	}
	return paths, nil
}

// Commits lists what the PR would bring along. GitHub returns at most 250 commits here.
func (c *Client) Commits(ctx context.Context, id domain.PRID) ([]domain.SHA, error) {
	type commit struct {
		SHA string `json:"sha"`
	}
	items, err := list[commit](ctx, c, c.pullURL(id)+"/commits", url.Values{})
	if err != nil {
		return nil, err
	}
	commits := make([]domain.SHA, 0, len(items))
	for _, item := range items {
		commits = append(commits, domain.SHA(item.SHA))
	}
	return commits, nil
}

func (c *Client) OpenPullRequests(ctx context.Context) ([]domain.PullRequest, error) {
	pulls, err := list[pullRequest](ctx, c, c.repoURL+"/pulls", url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	result := make([]domain.PullRequest, 0, len(pulls))
	for _, pr := range pulls {
		result = append(result, c.toDomain(pr))
	}
	return result, nil
}

// MergedPullRequestFrom devolve o PR mais recente que entrou a partir da branch, desde que ela
// não tenha PR aberto: um PR aberto na branch quer dizer que o pai atual ainda não entrou.
func (c *Client) MergedPullRequestFrom(ctx context.Context, sourceBranch string) (domain.PullRequest, bool, error) {
	query := url.Values{"state": {"all"}, "head": {c.owner + ":" + sourceBranch}}
	pulls, err := list[pullRequest](ctx, c, c.repoURL+"/pulls", query)
	if err != nil {
		return domain.PullRequest{}, false, err
	}
	var latest pullRequest
	for _, candidate := range pulls {
		if candidate.Head.Ref != sourceBranch || !strings.EqualFold(candidate.Head.Repo.Name, c.config.Repository) {
			continue
		}
		if candidate.State == "open" {
			return domain.PullRequest{}, false, nil
		}
		if candidate.MergedAt.After(latest.MergedAt) {
			latest = candidate
		}
	}
	return c.toDomain(latest), latest.Number != 0, nil
}

type review struct {
	User        user      `json:"user"`
	Association string    `json:"author_association"`
	State       string    `json:"state"`
	Commit      string    `json:"commit_id"`
	SubmittedAt time.Time `json:"submitted_at"`
}

func reviewState(pr pullRequest, reviews []review) ([]domain.Participant, []domain.Approval) {
	requested := make(map[int64]bool, len(pr.Reviewers))
	latest := make(map[int64]review)
	var ordered []int64
	for _, u := range pr.Reviewers {
		if u.ID == 0 || u.Type != "User" || u.ID == pr.User.ID || requested[u.ID] {
			continue
		}
		requested[u.ID] = true
		ordered = append(ordered, u.ID)
		latest[u.ID] = review{User: u}
	}
	// GitHub lists reviews in submission order. Comments do not replace decisions.
	for _, r := range reviews {
		if r.User.ID == 0 || r.User.Type != "User" || r.User.ID == pr.User.ID || r.SubmittedAt.IsZero() {
			continue
		}
		if !requested[r.User.ID] && !trustedAssociation(r.Association) {
			continue
		}
		switch r.State {
		case "APPROVED", "CHANGES_REQUESTED", "DISMISSED":
			if _, exists := latest[r.User.ID]; !exists {
				ordered = append(ordered, r.User.ID)
			}
			latest[r.User.ID] = r
		}
	}
	var approvals []domain.Approval
	participants := make([]domain.Participant, 0, len(ordered)+len(pr.RequestedTeams))
	for _, id := range ordered {
		r := latest[id]
		approved := r.State == "APPROVED" && !requested[id]
		participants = append(participants, domain.Participant{
			User: r.User.domainID(), Name: r.User.Login, Role: domain.RoleReviewer,
			Approved: approved, ChangesRequested: r.State == "CHANGES_REQUESTED",
		})
		if approved {
			approvals = append(approvals, domain.Approval{User: r.User.domainID(), At: r.SubmittedAt, CommitSHA: domain.SHA(r.Commit)})
		}
	}
	for _, team := range pr.RequestedTeams {
		participants = append(participants, domain.Participant{
			User: domain.UserID("team:" + team.Slug), Name: team.Slug, Role: domain.RoleReviewer,
		})
	}
	return participants, approvals
}

func trustedAssociation(association string) bool {
	switch association {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}
