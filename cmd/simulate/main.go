// Command simulate reproduces, without writing anything, what the bot would decide for every
// open pull request of a Bitbucket repository. It runs the bot's own adapter and policy, so the
// verdicts are the ones the service would record, and adds diagnostics the bot does not make:
// draft PRs, pipelines outside the adapter's window, conflicts reported by the diffstat, stack
// retargets and a projection of how the stacks would unwind if every new gate came back green.
//
// Every HTTP request goes through readOnlyTransport, which accepts only GET on the Bitbucket API.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/makershub/mergebot/internal/adapters/bitbucket"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
)

const apiBase = "https://" + apiHost + "/2.0"

type options struct {
	envFile   string
	workspace string
	repo      string
	target    string
	outDir    string
	cacheDir  string
	workers   int
	approvals int
}

func main() {
	var o options
	home, _ := os.UserHomeDir()
	flag.StringVar(&o.envFile, "env", filepath.Join(home, ".claude", "scripts", "atlassian", "faz-atlassian.env"),
		"arquivo KEY=VALUE com BITBUCKET_API_TOKEN e BITBUCKET_EMAIL ou ATLASSIAN_EMAIL")
	flag.StringVar(&o.workspace, "workspace", "", "workspace do Bitbucket (padrão: BITBUCKET_WORKSPACE do arquivo)")
	flag.StringVar(&o.repo, "repo", "", "repositório do Bitbucket")
	flag.StringVar(&o.target, "target", "main", "branch de destino do bot")
	flag.StringVar(&o.outDir, "out", "simulation", "pasta onde gravar report.md e decisions.json")
	flag.StringVar(&o.cacheDir, "cache", "", "pasta de cache das respostas GET; reexecuções não repetem chamadas")
	flag.IntVar(&o.workers, "workers", 4, "PRs avaliados em paralelo")
	flag.IntVar(&o.approvals, "min-approvals", 0, "aprovações exigidas depois do último push (0: todo revisor), como MIN_APPROVALS")
	flag.Parse()
	if o.repo == "" {
		log.Fatal("informe -repo")
	}
	if err := run(context.Background(), o); err != nil {
		log.Fatal(err)
	}
}

type credentials struct {
	user, token, workspace string
}

func loadCredentials(path string) (credentials, error) {
	f, err := os.Open(path)
	if err != nil {
		return credentials{}, err
	}
	defer f.Close()
	values := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			values[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	c := credentials{token: values["BITBUCKET_API_TOKEN"], workspace: values["BITBUCKET_WORKSPACE"]}
	for _, k := range []string{"BITBUCKET_EMAIL", "ATLASSIAN_EMAIL", "BITBUCKET_USERNAME"} {
		if c.user == "" {
			c.user = values[k]
		}
	}
	switch {
	case c.token == "":
		return c, fmt.Errorf("%s não define BITBUCKET_API_TOKEN", path)
	case c.user == "":
		return c, fmt.Errorf("%s não define BITBUCKET_EMAIL nem ATLASSIAN_EMAIL", path)
	}
	return c, s.Err()
}

// prInfo holds fields of the PR the bot's adapter does not map.
type prInfo struct {
	Title  string `json:"title"`
	Draft  bool   `json:"draft"`
	Author struct {
		Name string `json:"display_name"`
	} `json:"author"`
	Created time.Time `json:"created_on"`
	Updated time.Time `json:"updated_on"`
	Links   struct {
		HTML struct {
			Href string `json:"href"`
		} `json:"html"`
	} `json:"links"`
}

type gateCheck struct {
	Pipeline bool   `json:"pipeline"`
	Status   string `json:"status"`
	Created  string `json:"created"`
	// WouldMerge says whether the bot would merge the PR if the adapter saw this pipeline.
	WouldMerge bool `json:"wouldMerge"`
}

type evaluation struct {
	PR        domain.PullRequest `json:"pr"`
	Info      prInfo             `json:"info"`
	Decision  domain.Decision    `json:"decision"`
	Error     string             `json:"error,omitempty"`
	Conflicts []string           `json:"conflicts,omitempty"`
	Gate      *gateCheck         `json:"gateCheck,omitempty"`
	// RetargetFrom is what the adapter's MergedPullRequestFrom returned for this PR's
	// destination. The bot's stack healing retargets the PR to the target branch whenever it is
	// found, whatever its state; only a MERGED one justifies it.
	RetargetFrom *domain.PullRequest `json:"retargetFrom,omitempty"`
	Projection   projection          `json:"projection"`

	snapshot domain.Snapshot
	parent   *evaluation
	children []*evaluation
}

func (e *evaluation) failed() bool { return e.Error != "" }

// wrongRetarget: the bot would retarget this PR now, but the parent it found is not merged.
func (e *evaluation) wrongRetarget() bool {
	return e.RetargetFrom != nil && e.RetargetFrom.State != domain.PRStateMerged
}

type simulation struct {
	opts     options
	creds    credentials
	client   *bitbucket.Client
	raw      *http.Client
	policy   domain.Policy
	repoURL  string
	started  time.Time
	evals    []*evaluation
	byID     map[domain.PRID]*evaluation
	bySource map[string]*evaluation
	tr       *readOnlyTransport
}

func run(ctx context.Context, o options) error {
	creds, err := loadCredentials(o.envFile)
	if err != nil {
		return err
	}
	if o.workspace == "" {
		o.workspace = creds.workspace
	}
	if o.workspace == "" {
		return errors.New("informe -workspace")
	}
	tr, err := newReadOnlyTransport(http.DefaultTransport, creds.user, creds.token, o.cacheDir, 6)
	if err != nil {
		return err
	}
	// The bot's adapter builds its own http.Client without a transport, so it uses this one.
	http.DefaultTransport = tr
	policy, err := rules.DefaultPolicy(rules.Config{
		TargetBranch: o.target, SensitivePatterns: rules.DefaultSensitivePatterns, MinApprovals: o.approvals,
	})
	if err != nil {
		return err
	}
	sim := &simulation{
		opts: o, creds: creds, tr: tr, policy: policy, started: time.Now(),
		client: bitbucket.NewClient(bitbucket.Config{
			BaseURL: apiBase, Workspace: o.workspace, Repository: o.repo, Token: creds.token, Timeout: 15 * time.Minute,
		}),
		raw:     &http.Client{Timeout: 15 * time.Minute},
		repoURL: apiBase + "/repositories/" + url.PathEscape(o.workspace) + "/" + url.PathEscape(o.repo),
	}
	if err := sim.collect(ctx); err != nil {
		return err
	}
	sim.link(ctx)
	sim.checkGates(ctx)
	sim.project()
	if tr.refused.Load() > 0 {
		return fmt.Errorf("%d escrita(s) foram recusadas pelo transporte somente leitura", tr.refused.Load())
	}
	return sim.write()
}

func (s *simulation) collect(ctx context.Context) error {
	open, err := s.client.OpenPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("listar PRs abertos: %w", err)
	}
	log.Printf("%d PRs abertos", len(open))
	s.byID = make(map[domain.PRID]*evaluation, len(open))
	s.bySource = make(map[string]*evaluation, len(open))
	for _, pr := range open {
		e := &evaluation{PR: pr}
		s.evals = append(s.evals, e)
		s.byID[pr.ID] = e
		s.bySource[pr.SourceBranch] = e
	}
	sort.Slice(s.evals, func(i, j int) bool { return s.evals[i].PR.ID < s.evals[j].PR.ID })

	jobs := make(chan *evaluation)
	var wg sync.WaitGroup
	var done int64
	var mu sync.Mutex
	for range max(1, s.opts.workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for e := range jobs {
				s.evaluate(ctx, e)
				mu.Lock()
				done++
				if done%20 == 0 || int(done) == len(s.evals) {
					log.Printf("avaliados %d/%d (rede %d, cache %d)", done, len(s.evals), s.tr.network.Load(), s.tr.hits.Load())
				}
				mu.Unlock()
			}
		}()
	}
	// PRs into the target first: they are the ones the bot could merge now.
	ordered := append([]*evaluation(nil), s.evals...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].PR.DestinationBranch == s.opts.target && ordered[j].PR.DestinationBranch != s.opts.target
	})
	for _, e := range ordered {
		jobs <- e
	}
	close(jobs)
	wg.Wait()
	return nil
}

func (s *simulation) evaluate(ctx context.Context, e *evaluation) {
	snap, err := s.client.Snapshot(ctx, e.PR.ID)
	if err != nil {
		e.Error = err.Error()
		return
	}
	e.snapshot = snap
	e.PR = snap.PullRequest
	e.Decision = domain.Decide(snap, s.policy)
	prURL := s.repoURL + "/pullrequests/" + fmt.Sprint(e.PR.ID)
	if err := s.getJSON(ctx, prURL, &e.Info); err != nil {
		log.Printf("PR #%d: detalhes extras: %v", e.PR.ID, err)
	}
	conflicts, err := s.conflicts(ctx, prURL+"/diffstat?"+url.Values{"pagelen": {"500"}}.Encode())
	if err != nil {
		log.Printf("PR #%d: diffstat: %v", e.PR.ID, err)
	}
	e.Conflicts = conflicts
}

// conflicts re-reads the diffstat the adapter already fetched (cache hits) and keeps the
// paths Bitbucket marks as conflicting with the destination.
func (s *simulation) conflicts(ctx context.Context, target string) ([]string, error) {
	var paths []string
	for i := 0; target != "" && i < 20; i++ {
		var page struct {
			Values []struct {
				Status string `json:"status"`
				Old    *struct {
					Path string `json:"path"`
				} `json:"old"`
				New *struct {
					Path string `json:"path"`
				} `json:"new"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := s.getJSON(ctx, target, &page); err != nil {
			return paths, err
		}
		for _, v := range page.Values {
			if v.Status == "added" || v.Status == "removed" || v.Status == "modified" || v.Status == "renamed" {
				continue
			}
			switch {
			case v.New != nil:
				paths = append(paths, v.New.Path+" ("+v.Status+")")
			case v.Old != nil:
				paths = append(paths, v.Old.Path+" ("+v.Status+")")
			}
		}
		target = page.Next
	}
	return paths, nil
}

func (s *simulation) getJSON(ctx context.Context, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.raw.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// link reproduces the reconciler's view of stacks: a PR whose destination is not the target is
// a stack child, and the bot asks whether a PR from that destination branch was already merged.
func (s *simulation) link(ctx context.Context) {
	for _, e := range s.evals {
		if e.PR.DestinationBranch == s.opts.target {
			continue
		}
		if parent := s.bySource[e.PR.DestinationBranch]; parent != nil {
			e.parent = parent
			parent.children = append(parent.children, e)
		}
		if e.failed() {
			continue
		}
		merged, found, err := s.client.MergedPullRequestFrom(ctx, e.PR.DestinationBranch)
		if err != nil {
			log.Printf("PR #%d: procurar pai mergeado: %v", e.PR.ID, err)
			continue
		}
		if found {
			e.RetargetFrom = &merged
		}
	}
	for _, e := range s.evals {
		sort.Slice(e.children, func(i, j int) bool { return e.children[i].PR.ID < e.children[j].PR.ID })
	}
}

// checkGates looks, for PRs into the target that the bot holds for lack of a gate, whether a
// pipeline exists on the head commit outside the 50 most recent pipelines the adapter reads.
func (s *simulation) checkGates(ctx context.Context) {
	for _, e := range s.evals {
		if e.failed() || e.PR.DestinationBranch != s.opts.target || !gateMissing(e.Decision) {
			continue
		}
		if s.tr.nearLimit.Load() {
			log.Print("perto do limite da API: parei o diagnóstico de gates")
			return
		}
		var commit struct {
			Hash string `json:"hash"`
		}
		if err := s.getJSON(ctx, s.repoURL+"/commit/"+url.PathEscape(string(e.PR.HeadSHA)), &commit); err != nil {
			log.Printf("PR #%d: resolver o commit: %v", e.PR.ID, err)
			continue
		}
		var page struct {
			Values []struct {
				Created time.Time `json:"created_on"`
				State   struct {
					Name   string `json:"name"`
					Result *struct {
						Name string `json:"name"`
					} `json:"result"`
				} `json:"state"`
				Target struct {
					Commit struct {
						Hash string `json:"hash"`
					} `json:"commit"`
				} `json:"target"`
			} `json:"values"`
		}
		query := url.Values{"sort": {"-created_on"}, "pagelen": {"5"}, "target.commit.hash": {commit.Hash}}
		if err := s.getJSON(ctx, s.repoURL+"/pipelines/?"+query.Encode(), &page); err != nil {
			log.Printf("PR #%d: pipelines do topo: %v", e.PR.ID, err)
			continue
		}
		check := &gateCheck{}
		for _, p := range page.Values {
			if p.Target.Commit.Hash != commit.Hash {
				continue
			}
			check.Pipeline = true
			check.Status = p.State.Name
			if p.State.Result != nil {
				check.Status = p.State.Result.Name
			}
			check.Created = p.Created.Format("2006-01-02")
			break
		}
		if check.Status == "SUCCESSFUL" {
			snap := e.snapshot
			snap.Pipeline = &domain.Pipeline{CommitSHA: snap.PullRequest.HeadSHA, Status: domain.PipelineSuccessful}
			check.WouldMerge = domain.Decide(snap, s.policy).Action == domain.ActionMerge
		}
		e.Gate = check
	}
}

func gateMissing(d domain.Decision) bool {
	for _, v := range d.Blocking() {
		if v.Rule == rules.IDGateGreenOnHead && strings.Contains(v.Reason, "nenhum gate") {
			return true
		}
	}
	return false
}

func (s *simulation) write() error {
	if err := os.MkdirAll(s.opts.outDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.evals, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.opts.outDir, "decisions.json"), data, 0o600); err != nil {
		return err
	}
	report := filepath.Join(s.opts.outDir, "report.md")
	if err := os.WriteFile(report, []byte(s.report()), 0o600); err != nil {
		return err
	}
	log.Printf("relatório em %s (chamadas à API: %d pela rede, %d do cache, %d escritas recusadas)",
		report, s.tr.network.Load(), s.tr.hits.Load(), s.tr.refused.Load())
	return nil
}
