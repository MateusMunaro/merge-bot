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
	snap.DestinationChangedAt = destinationChangedAt(entries, snap.PullRequest.DestinationBranch)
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

// destinationChangedAt acha quando o PR passou a apontar para destination: o aviso mais antigo
// depois do último que trazia outro destino. Sem outro destino no histórico, não houve troca.
func destinationChangedAt(entries []activityDTO, destination string) time.Time {
	var lastElsewhere time.Time
	for _, e := range entries {
		if e.Update == nil || e.Update.Destination.Branch.Name == "" || e.Update.Destination.Branch.Name == destination {
			continue
		}
		if e.Update.Date.After(lastElsewhere) {
			lastElsewhere = e.Update.Date
		}
	}
	var changed time.Time
	for _, e := range entries {
		if lastElsewhere.IsZero() || e.Update == nil || !e.Update.Date.After(lastElsewhere) {
			continue
		}
		if changed.IsZero() || e.Update.Date.Before(changed) {
			changed = e.Update.Date
		}
	}
	return changed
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

// loadPipeline procura o gate pelo commit do topo. A lista geral de pipelines só traz os mais
// recentes do repositório inteiro, e num repositório movimentado o gate do topo sai dela em
// poucos dias. Ela fica de reserva, para contar que o gate que existe é de outro commit.
func (c *Client) loadPipeline(ctx context.Context, snap *domain.Snapshot) error {
	pr := snap.PullRequest
	gate, found, err := c.gateOnHead(ctx, pr)
	if err != nil {
		return err
	}
	if !found {
		recent, err := c.pipelines(ctx, url.Values{"sort": {"-created_on"}, "pagelen": {"50"}})
		if err != nil {
			return err
		}
		gate, found = c.latestGate(recent, pr)
	}
	if !found {
		return nil
	}
	pipeline, err := c.toPipeline(ctx, gate)
	snap.Pipeline = &pipeline
	return err
}

func (c *Client) gateOnHead(ctx context.Context, pr domain.PullRequest) (pipelineDTO, bool, error) {
	if pr.HeadSHA == "" {
		return pipelineDTO{}, false, nil
	}
	hash, err := c.fullHash(ctx, pr.HeadSHA)
	if err != nil {
		return pipelineDTO{}, false, err
	}
	onHead, err := c.pipelines(ctx, url.Values{"target.commit.hash": {string(hash)}, "sort": {"-created_on"}, "pagelen": {"20"}})
	if err != nil {
		return pipelineDTO{}, false, err
	}
	gate, found := c.latestGate(onHead, pr)
	return gate, found, nil
}

func (c *Client) pipelines(ctx context.Context, query url.Values) ([]pipelineDTO, error) {
	var p page[pipelineDTO]
	if err := c.call(ctx, http.MethodGet, c.repoURL("pipelines/", query), nil, &p); err != nil {
		return nil, err
	}
	return p.Values, nil
}

// fullHash completa o hash do topo: a API de PRs devolve só 12 caracteres, e o filtro de
// pipelines por commit só aceita o hash inteiro.
func (c *Client) fullHash(ctx context.Context, sha domain.SHA) (domain.SHA, error) {
	const fullLength = 40
	if len(sha) >= fullLength {
		return sha, nil
	}
	if full, ok := c.hashes.Load(sha); ok {
		return full.(domain.SHA), nil
	}
	var commit struct {
		Hash string `json:"hash"`
	}
	if err := c.call(ctx, http.MethodGet, c.repoURL("commit/"+url.PathEscape(string(sha)), nil), nil, &commit); err != nil {
		return "", fmt.Errorf("completar o hash do commit %s: %w", sha, err)
	}
	full := domain.SHA(commit.Hash)
	if len(full) != fullLength || !full.Matches(sha) {
		return "", fmt.Errorf("o Bitbucket devolveu o hash %q para o commit %s", full, sha)
	}
	c.hashes.Store(sha, full)
	return full, nil
}

// latestGate escolhe o gate que melhor responde pelo PR, entre pipelines do mais novo ao mais
// antigo: no topo e contra o destino atual; senão, no topo contra outro destino; senão, o último.
// Os dois de reserva não liberam o merge, só explicam o que falta.
func (c *Client) latestGate(pipelines []pipelineDTO, pr domain.PullRequest) (pipelineDTO, bool) {
	var latest, onHead *pipelineDTO
	for i := range pipelines {
		dto := &pipelines[i]
		if !c.isGateOf(*dto, pr) {
			continue
		}
		if latest == nil {
			latest = dto
		}
		if !domain.SHA(dto.Target.Commit.Hash).Matches(pr.HeadSHA) {
			continue
		}
		if dto.Target.Destination == "" || dto.Target.Destination == pr.DestinationBranch {
			return *dto, true
		}
		if onHead == nil {
			onHead = dto
		}
	}
	switch {
	case onHead != nil:
		return *onHead, true
	case latest != nil:
		return *latest, true
	default:
		return pipelineDTO{}, false
	}
}

// isGateOf separa o gate dos outros pipelines da branch. Um pipeline custom rodado à mão, como um
// build de imagem, não prova o PR. Com GateSelector, o gate é justamente esse custom.
func (c *Client) isGateOf(dto pipelineDTO, pr domain.PullRequest) bool {
	t := dto.Target
	if c.config.GateSelector != "" {
		return t.Selector.Pattern == c.config.GateSelector && t.RefName == pr.SourceBranch
	}
	return t.PullRequest != nil && domain.PRID(t.PullRequest.ID) == pr.ID && t.Selector.Type == "pull-requests"
}

// ActivePipelines conta os pipelines na fila ou rodando, de qualquer PR ou branch. Olha os 100 mais
// recentes: um pipeline mais velho que isso e ainda ativo é um que travou.
func (c *Client) ActivePipelines(ctx context.Context) (int, error) {
	recent, err := c.pipelines(ctx, url.Values{"sort": {"-created_on"}, "pagelen": {"100"}})
	if err != nil {
		return 0, err
	}
	active := 0
	for _, p := range recent {
		if p.State.active() {
			active++
		}
	}
	return active, nil
}

func (c *Client) Commits(ctx context.Context, id domain.PRID) ([]domain.SHA, error) {
	type commitDTO struct {
		Hash string `json:"hash"`
	}
	dtos, err := collect[commitDTO](ctx, c, c.repoURL(c.pullRequestPath(id, "commits"), url.Values{"pagelen": {"100"}}))
	if err != nil {
		return nil, err
	}
	commits := make([]domain.SHA, 0, len(dtos))
	for _, dto := range dtos {
		commits = append(commits, domain.SHA(dto.Hash))
	}
	return commits, nil
}

func (c *Client) toPipeline(ctx context.Context, dto pipelineDTO) (domain.Pipeline, error) {
	pipeline := domain.Pipeline{
		CommitSHA: domain.SHA(dto.Target.Commit.Hash), DestinationBranch: dto.Target.Destination, Status: pipelineStatus(dto.State),
	}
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

// MergedPullRequestFrom devolve o PR mais recente que entrou a partir da branch, desde que ela
// não tenha PR aberto. O Bitbucket ignora o parâmetro state quando a consulta tem q, então o
// estado vai dentro do q. Um PR aberto na branch quer dizer que o pai atual ainda não entrou,
// mesmo que um PR antigo dela já tenha entrado.
func (c *Client) MergedPullRequestFrom(ctx context.Context, sourceBranch string) (domain.PullRequest, bool, error) {
	query := url.Values{
		"q":       {fmt.Sprintf(`source.branch.name=%q AND (state="OPEN" OR state="MERGED")`, sourceBranch)},
		"sort":    {"-updated_on"},
		"pagelen": {"50"},
	}
	dtos, err := collect[pullRequestDTO](ctx, c, c.repoURL("pullrequests", query))
	if err != nil {
		return domain.PullRequest{}, false, err
	}
	var merged *pullRequestDTO
	for i, dto := range dtos {
		if dto.Source.Branch.Name != sourceBranch {
			continue
		}
		switch domain.PRState(dto.State) {
		case domain.PRStateOpen:
			return domain.PullRequest{}, false, nil
		case domain.PRStateMerged:
			if merged == nil {
				merged = &dtos[i]
			}
		}
	}
	if merged == nil {
		return domain.PullRequest{}, false, nil
	}
	return merged.toDomain(), true, nil
}
