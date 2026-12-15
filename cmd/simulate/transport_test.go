package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/adapters/bitbucket"
	"github.com/makershub/mergebot/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func recordingBase(t *testing.T, calls *atomic.Int32) http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("chegou à rede um %s %s", r.Method, r.URL)
		}
		user, token, ok := r.BasicAuth()
		if !ok || user != "dev@example.com" || token != "secret" {
			t.Errorf("autenticação inesperada: %q", r.Header.Get("Authorization"))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"values":[]}`)), Request: r}, nil
	})
}

func TestTransportRefusesEverythingButGet(t *testing.T) {
	var calls atomic.Int32
	tr, err := newReadOnlyTransport(recordingBase(t, &calls), "dev@example.com", "secret", t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req, _ := http.NewRequest(method, "https://api.bitbucket.org/2.0/repositories/w/r/pullrequests/1/merge", nil)
		if _, err := tr.RoundTrip(req); !errors.As(err, &errWriteRefused{}) {
			t.Errorf("%s deveria ser recusado, veio %v", method, err)
		}
	}
	other, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if _, err := tr.RoundTrip(other); err == nil {
		t.Error("GET fora da API do Bitbucket deveria ser recusado")
	}
	for range 2 {
		req, _ := http.NewRequest(http.MethodGet, "https://api.bitbucket.org/2.0/repositories/w/r/pullrequests?state=OPEN", nil)
		req.Header.Set("Authorization", "Bearer secret")
		resp, err := tr.RoundTrip(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET: %v", err)
		}
		resp.Body.Close()
	}
	if calls.Load() != 1 {
		t.Errorf("o segundo GET deveria vir do cache, houve %d chamadas", calls.Load())
	}
}

func TestAdapterWritesNeverReachTheNetwork(t *testing.T) {
	var calls atomic.Int32
	tr, err := newReadOnlyTransport(recordingBase(t, &calls), "dev@example.com", "secret", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	previous := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = previous })

	client := bitbucket.NewClient(bitbucket.Config{BaseURL: apiBase, Workspace: "w", Repository: "r", Token: "secret", Timeout: time.Second})
	ctx := context.Background()
	pr := domain.PullRequest{ID: 7, SourceBranch: "feature", DestinationBranch: "main", HeadSHA: "abcdef1234567"}
	if _, err := client.Merge(ctx, pr); err == nil {
		t.Error("Merge deveria falhar")
	}
	writes := map[string]error{
		"Retarget":     client.Retarget(ctx, pr),
		"TriggerGate":  client.TriggerGate(ctx, pr),
		"DeleteBranch": client.DeleteBranch(ctx, pr.SourceBranch),
		"EditComment":  client.EditComment(ctx, pr.ID, 1, "x"),
	}
	if _, err := client.CreateComment(ctx, pr.ID, "x"); err == nil {
		t.Error("CreateComment deveria falhar")
	}
	for name, err := range writes {
		if err == nil {
			t.Errorf("%s deveria falhar", name)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("nenhuma escrita deveria chegar à rede, houve %d chamadas", calls.Load())
	}
	if tr.refused.Load() != 6 {
		t.Errorf("esperava 6 escritas recusadas, houve %d", tr.refused.Load())
	}
}
