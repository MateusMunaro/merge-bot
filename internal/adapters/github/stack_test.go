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
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/config"
	"github.com/makershub/mergebot/internal/domain"
)

// Uma branch reaproveitada tem um PR antigo que entrou e o pai atual aberto. Enquanto houver PR
// aberto na branch, o pai não entrou e o filho não pode ser promovido.
func TestMergedPullRequestFromIgnoresReusedBranch(t *testing.T) {
	const merged = `{"number":1,"state":"closed","merged_at":"2026-11-01T10:00:00Z","head":{"ref":"feat/x","repo":{"full_name":"acme/project"}},"base":{"ref":"dev"}}`
	const open = `{"number":3,"state":"open","head":{"ref":"feat/x","repo":{"full_name":"acme/project"}},"base":{"ref":"dev"}}`
	cases := []struct {
		name  string
		pulls string
		want  domain.PRID
	}{
		{"só o PR que entrou", "[" + merged + "]", 1},
		{"PR antigo que entrou e pai atual aberto", "[" + open + "," + merged + "]", 0},
		{"pai aberto", "[" + open + "]", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := stackClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/acme/project/pulls" || r.URL.Query().Get("state") != "all" ||
					r.URL.Query().Get("head") != "acme:feat/x" {
					t.Errorf("consulta inesperada: %s", r.URL)
				}
				fmt.Fprint(w, tc.pulls)
			})
			pr, found, err := client.MergedPullRequestFrom(context.Background(), "feat/x")
			if err != nil {
				t.Fatal(err)
			}
			if got := map[bool]domain.PRID{true: pr.ID}[found]; got != tc.want {
				t.Fatalf("esperava o PR #%d, veio #%d (achou=%v)", tc.want, got, found)
			}
		})
	}
}

func stackClient(t *testing.T, pulls http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/app/installations/7/access_tokens" {
			_ = json.NewEncoder(w).Encode(installationToken{Value: "installation-token", ExpiresAt: time.Now().Add(time.Hour)})
			return
		}
		pulls(w, r)
	}))
	t.Cleanup(server.Close)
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
	return client
}
