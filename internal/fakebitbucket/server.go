package fakebitbucket

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"
)

const api = "/2.0/repositories/{ws}/{repo}/"

type Server struct {
	mu           sync.Mutex
	state        State
	nextComment  int64
	nextPipeline int
	emitter      Emitter
	async        bool
	now          func() time.Time
	logger       *slog.Logger
}

type Option func(*Server)

func WithAsyncEmission() Option {
	return func(s *Server) { s.async = true }
}

func WithClock(now func() time.Time) Option {
	return func(s *Server) { s.now = now }
}

func New(emitter Emitter, logger *slog.Logger, options ...Option) *Server {
	s := &Server{emitter: emitter, logger: logger, now: func() time.Time { return time.Now().UTC() }}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *Server) Load(scenario Scenario) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = State{Scenario: scenario}
	s.nextComment = 0
	s.nextPipeline = len(scenario.Pipelines)
}

func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	var copied State
	encoded, _ := json.Marshal(s.state)
	_ = json.Unmarshal(encoded, &copied)
	return copied
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+api+"pullrequests", s.listPullRequests)
	mux.HandleFunc("GET "+api+"pullrequests/{id}", s.withPR(s.getPullRequest))
	mux.HandleFunc("PUT "+api+"pullrequests/{id}", s.withPR(s.updatePullRequest))
	mux.HandleFunc("GET "+api+"pullrequests/{id}/activity", s.withPR(s.getActivity))
	mux.HandleFunc("GET "+api+"pullrequests/{id}/tasks", s.withPR(s.getTasks))
	mux.HandleFunc("GET "+api+"pullrequests/{id}/diffstat", s.withPR(s.getDiffstat))
	mux.HandleFunc("POST "+api+"pullrequests/{id}/merge", s.withPR(s.merge))
	mux.HandleFunc("POST "+api+"pullrequests/{id}/comments", s.withPR(s.createComment))
	mux.HandleFunc("PUT "+api+"pullrequests/{id}/comments/{cid}", s.withPR(s.editComment))
	mux.HandleFunc("GET "+api+"pipelines/{$}", s.listPipelines)
	mux.HandleFunc("POST "+api+"pipelines/{$}", s.triggerPipeline)
	mux.HandleFunc("GET "+api+"pipelines/{uuid}/steps/{$}", s.listSteps)
	mux.HandleFunc("DELETE "+api+"refs/branches/{name...}", s.deleteBranch)
	mux.HandleFunc("PUT /_admin/scenario", s.loadScenario)
	mux.HandleFunc("GET /_admin/state", s.dumpState)
	mux.HandleFunc("POST /_admin/webhooks/{id}", s.sendWebhook)
	mux.HandleFunc("POST /_admin/webhooks", s.sendWebhook)
	return mux
}

type prHandler func(w http.ResponseWriter, r *http.Request, pr *PR)

func (s *Server) withPR(next prHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "id inválido")
			return
		}
		s.mu.Lock()
		pr := s.find(id)
		if pr == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "PR não encontrado")
			return
		}
		next(w, r, pr)
		s.mu.Unlock()
	}
}

func (s *Server) find(id int64) *PR {
	for i := range s.state.Scenario.PullRequests {
		if s.state.Scenario.PullRequests[i].ID == id {
			return &s.state.Scenario.PullRequests[i]
		}
	}
	return nil
}

var sourceBranchQuery = regexp.MustCompile(`source\.branch\.name="([^"]+)"`)

func (s *Server) listPullRequests(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "OPEN"
	}
	var source string
	if m := sourceBranchQuery.FindStringSubmatch(r.URL.Query().Get("q")); m != nil {
		source = m[1]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	values := make([]any, 0)
	for _, pr := range s.state.Scenario.PullRequests {
		if pr.State == state && (source == "" || pr.Source == source) {
			values = append(values, pullRequestJSON(pr))
		}
	}
	writeJSON(w, http.StatusOK, page(values))
}

func (s *Server) getPullRequest(w http.ResponseWriter, _ *http.Request, pr *PR) {
	writeJSON(w, http.StatusOK, pullRequestJSON(*pr))
}

func (s *Server) updatePullRequest(w http.ResponseWriter, r *http.Request, pr *PR) {
	var body struct {
		Destination *struct {
			Branch struct {
				Name string `json:"name"`
			} `json:"branch"`
		} `json:"destination"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Destination != nil && body.Destination.Branch.Name != pr.Destination {
		pr.Destination = body.Destination.Branch.Name
		pr.Activity = append(pr.Activity, Activity{Kind: "update", Date: s.now(), Commit: pr.Head})
		s.record(Write{Kind: "retarget", PR: pr.ID, Branch: pr.Destination})
		s.notify(EventPullRequestUpdated, pr.ID)
	}
	writeJSON(w, http.StatusOK, pullRequestJSON(*pr))
}

func (s *Server) getActivity(w http.ResponseWriter, _ *http.Request, pr *PR) {
	entries := append([]Activity(nil), pr.Activity...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Date.After(entries[j].Date) })
	values := make([]any, 0, len(entries))
	for _, a := range entries {
		values = append(values, activityJSON(a))
	}
	writeJSON(w, http.StatusOK, page(values))
}

func (s *Server) getTasks(w http.ResponseWriter, _ *http.Request, pr *PR) {
	values := make([]any, 0, pr.OpenTasks)
	for range pr.OpenTasks {
		values = append(values, map[string]string{"state": "UNRESOLVED"})
	}
	writeJSON(w, http.StatusOK, page(values))
}

func (s *Server) getDiffstat(w http.ResponseWriter, _ *http.Request, pr *PR) {
	values := make([]any, 0, len(pr.ChangedPaths))
	for _, p := range pr.ChangedPaths {
		values = append(values, map[string]any{"new": map[string]string{"path": p}})
	}
	writeJSON(w, http.StatusOK, page(values))
}

func (s *Server) merge(w http.ResponseWriter, _ *http.Request, pr *PR) {
	if pr.State != "OPEN" {
		writeError(w, http.StatusBadRequest, "o PR não está aberto")
		return
	}
	switch pr.MergeBehavior {
	case MergeConflict:
		s.record(Write{Kind: "merge-conflict", PR: pr.ID})
		writeError(w, http.StatusConflict, "Merge conflict")
	case MergeRejected:
		s.record(Write{Kind: "merge-rejected", PR: pr.ID})
		writeError(w, http.StatusBadRequest, "branch restriction")
	case MergeAccepted:
		s.completeMerge(pr)
		w.Header().Set("Location", fmt.Sprintf("/merge/task-status/%d", pr.ID))
		w.WriteHeader(http.StatusAccepted)
	default:
		s.completeMerge(pr)
		s.notify(EventPullRequestFulfilled, pr.ID)
		writeJSON(w, http.StatusOK, pullRequestJSON(*pr))
	}
}

func (s *Server) completeMerge(pr *PR) {
	pr.State = "MERGED"
	s.record(Write{Kind: "merge", PR: pr.ID, Branch: pr.Destination, Detail: pr.Head})
}

func (s *Server) createComment(w http.ResponseWriter, r *http.Request, pr *PR) {
	body, ok := decodeComment(w, r)
	if !ok {
		return
	}
	s.nextComment++
	s.state.Comments = append(s.state.Comments, Comment{ID: s.nextComment, PR: pr.ID, Body: body})
	writeJSON(w, http.StatusCreated, map[string]int64{"id": s.nextComment})
}

func (s *Server) editComment(w http.ResponseWriter, r *http.Request, pr *PR) {
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id de comentário inválido")
		return
	}
	body, ok := decodeComment(w, r)
	if !ok {
		return
	}
	for i := range s.state.Comments {
		if c := &s.state.Comments[i]; c.ID == cid && c.PR == pr.ID {
			c.Body = body
			writeJSON(w, http.StatusOK, map[string]int64{"id": cid})
			return
		}
	}
	writeError(w, http.StatusNotFound, "comentário não encontrado")
}

func decodeComment(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Content struct {
			Raw string `json:"raw"`
		} `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return body.Content.Raw, true
}

func (s *Server) listPipelines(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pipelines := append([]Pipeline(nil), s.state.Scenario.Pipelines...)
	sort.SliceStable(pipelines, func(i, j int) bool { return pipelines[i].CreatedOn.After(pipelines[j].CreatedOn) })
	values := make([]any, 0, len(pipelines))
	for _, p := range pipelines {
		values = append(values, pipelineJSON(p))
	}
	writeJSON(w, http.StatusOK, page(values))
}

func (s *Server) triggerPipeline(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target struct {
			RefName     string `json:"ref_name"`
			Source      string `json:"source"`
			PullRequest *struct {
				ID string `json:"id"`
			} `json:"pullrequest"`
		} `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	branch := body.Target.RefName
	if branch == "" {
		branch = body.Target.Source
	}
	pr := s.pullRequestForTrigger(branch, body.Target.PullRequest)
	if pr == nil {
		writeError(w, http.StatusNotFound, "nenhum PR aberto para esse alvo")
		return
	}
	pipeline := s.rerun(*pr)
	s.state.Scenario.Pipelines = append(s.state.Scenario.Pipelines, pipeline)
	s.record(Write{Kind: "trigger-gate", PR: pr.ID, Branch: pr.Source, Detail: pipeline.Result})
	s.notify(EventCommitStatusUpdated, 0)
	writeJSON(w, http.StatusCreated, pipelineJSON(pipeline))
}

func (s *Server) pullRequestForTrigger(branch string, ref *struct {
	ID string `json:"id"`
}) *PR {
	if ref != nil {
		if id, err := strconv.ParseInt(ref.ID, 10, 64); err == nil {
			return s.find(id)
		}
	}
	for i := range s.state.Scenario.PullRequests {
		if pr := &s.state.Scenario.PullRequests[i]; pr.State == "OPEN" && pr.Source == branch {
			return pr
		}
	}
	return nil
}

func (s *Server) rerun(pr PR) Pipeline {
	s.nextPipeline++
	result := s.state.Scenario.RerunResult
	if result == "" {
		result = "SUCCESSFUL"
	}
	failedStep := ""
	if result != "SUCCESSFUL" {
		failedStep = "testes"
	}
	return Pipeline{
		UUID:       fmt.Sprintf("rerun-%d", s.nextPipeline),
		PRID:       pr.ID,
		Commit:     pr.Head,
		State:      "COMPLETED",
		Result:     result,
		FailedStep: failedStep,
		CreatedOn:  s.now(),
	}
}

func (s *Server) listSteps(w http.ResponseWriter, r *http.Request) {
	uuid := r.PathValue("uuid")
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.state.Scenario.Pipelines {
		if p.UUID == uuid {
			writeJSON(w, http.StatusOK, page(stepsJSON(p)))
			return
		}
	}
	writeError(w, http.StatusNotFound, "pipeline não encontrado")
}

func (s *Server) deleteBranch(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(Write{Kind: "delete-branch", Branch: r.PathValue("name")})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) loadScenario(w http.ResponseWriter, r *http.Request) {
	var scenario Scenario
	if err := json.NewDecoder(r.Body).Decode(&scenario); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Load(scenario)
	s.logger.Info("cenário carregado", "name", scenario.Name, "prs", len(scenario.PullRequests))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dumpState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.State())
}

func (s *Server) sendWebhook(w http.ResponseWriter, r *http.Request) {
	var id int64
	if raw := r.PathValue("id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "id inválido")
			return
		}
		id = parsed
	}
	event := r.URL.Query().Get("event")
	if event == "" {
		event = EventPullRequestUpdated
	}
	if err := s.emitter.Emit(r.Context(), event, id); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) record(write Write) {
	write.At = s.now()
	s.state.Writes = append(s.state.Writes, write)
}

func (s *Server) notify(event string, prID int64) {
	if !s.async {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.emitter.Emit(ctx, event, prID); err != nil {
			s.logger.Warn("falha ao enviar aviso", "event", event, "pr", prID, "error", err)
		}
	}()
}
