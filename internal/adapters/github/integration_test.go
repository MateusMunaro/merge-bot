package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/config"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
)

func TestGitHubSnapshotAndMerge(t *testing.T) {
	const head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const stale = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const currentReview = `{"user":{"id":2,"login":"reviewer","type":"User"},"author_association":"COLLABORATOR","state":"APPROVED","submitted_at":"2026-12-12T18:03:00Z","commit_id":%q}`
	const prPath = "/repos/acme/project/pulls/42"
	var stage atomic.Int32
	var tokenRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/app/installations/7/access_tokens" {
			var input map[string][]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || fmt.Sprint(input["repositories"]) != "[project]" {
				t.Errorf("escopo do token inesperado: %v, %v", input, err)
			}
			tokenRequests.Add(1)
			_ = json.NewEncoder(w).Encode(installationToken{Value: "installation-token", ExpiresAt: time.Now().Add(time.Hour)})
			return
		}
		if r.Header.Get("Authorization") != "Bearer installation-token" {
			t.Error("requisição sem token de instalação")
		}
		switch r.URL.Path {
		case prPath:
			fmt.Fprintf(w, `{"number":42,"state":"open","changed_files":1,"user":{"id":1},"head":{"ref":"change","sha":%q,"repo":{"full_name":"acme/project"}},"base":{"ref":"dev"}}`, head)
		case prPath + "/files":
			fmt.Fprint(w, `[{"filename":"main.go"}]`)
		case prPath + "/reviews":
			reviewHead := head
			if stage.Load() == 1 {
				reviewHead = stale
			}
			fmt.Fprintf(w, "["+currentReview+"]", reviewHead)
		case "/graphql":
			events, threads := "[]", "[]"
			if stage.Load() >= 4 || stage.Load() == 2 {
				events = `[{"createdAt":"2026-12-12T18:10:00Z","base":"dev"}]`
			}
			if stage.Load() == 3 {
				threads = `[{"isResolved":false}]`
			}
			fmt.Fprintf(w, `{"data":{"repository":{"pullRequest":{"headRefOid":%q,"baseRefName":"dev","timelineItems":{"nodes":%s},"reviewThreads":{"nodes":%s}}}}}`, head, events, threads)
		case "/repos/acme/project/actions/runs":
			createdAt := "2026-12-12T18:00:00Z"
			if stage.Load() == 4 {
				createdAt = "2026-12-12T18:11:00Z"
			}
			fmt.Fprintf(w, `{"workflow_runs":[{"check_suite_id":7,"created_at":%q,"event":"pull_request","head_sha":%q,"pull_requests":[{"number":42,"base":{"ref":"dev"}}]}]}`, createdAt, head)
		case "/repos/acme/project/commits/" + head + "/check-runs":
			if r.URL.Query().Get("check_name") != "build" {
				t.Errorf("check inesperado: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"check_runs":[{"id":1,"name":"build","head_sha":%q,"status":"completed","conclusion":"success","started_at":"2026-12-12T18:12:00Z","app":{"slug":"github-actions"},"check_suite":{"id":7}}]}`, head)
		case prPath + "/merge":
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); r.Method != http.MethodPut || err != nil || input["sha"] != head || input["merge_method"] != "squash" {
				t.Errorf("requisição de merge inesperada: %s %v, %v", r.Method, input, err)
			}
			fmt.Fprint(w, `{"merged":true}`)
		default:
			t.Errorf("endpoint inesperado: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	client, err := NewClient(config.GitHub{
		Repository: "acme/project", AppID: 8, InstallationID: 7, PrivateKey: string(privateKey),
		RequiredChecks: []string{"build"}, CheckApp: "github-actions", MergeMethod: "squash", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	client.baseURL = server.URL
	client.repoURL = server.URL + "/repos/acme/project"
	policy, err := rules.DefaultPolicy(rules.Config{TargetBranch: "dev", SensitivePatterns: rules.DefaultSensitivePatterns})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		stage   int32
		blocker domain.RuleID
	}{
		{0, ""},
		{1, rules.IDApprovalAfterPush},
		{2, rules.IDGateGreenOnHead},
		{3, rules.IDNoOpenTasks},
		{4, ""},
	} {
		stage.Store(tc.stage)
		snapshot, err := client.Snapshot(ctx, 42)
		if err != nil {
			t.Fatal(err)
		}
		decision := domain.Decide(snapshot, policy)
		if tc.blocker == "" {
			if decision.Action != domain.ActionMerge {
				t.Fatalf("PR pronto deveria liberar o merge: %+v", decision.Blocking())
			}
			result, err := client.Merge(ctx, snapshot.PullRequest)
			if err != nil || result.Outcome != app.MergeCompleted {
				t.Fatalf("merge: %+v, %v", result, err)
			}
			continue
		}
		blocking := decision.Blocking()
		if len(blocking) != 1 || blocking[0].Rule != tc.blocker || decision.Action == domain.ActionMerge {
			t.Errorf("fase %d: esperava %s bloquear o merge, veio %+v", tc.stage, tc.blocker, blocking)
		}
	}
	if count := tokenRequests.Load(); count != 1 {
		t.Errorf("esperava reaproveitar um token de instalação, houve %d solicitações", count)
	}
}
