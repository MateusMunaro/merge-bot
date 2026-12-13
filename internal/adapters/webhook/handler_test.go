package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/makershub/mergebot/internal/adapters/memory"
	"github.com/makershub/mergebot/internal/adapters/webhook"
	"github.com/makershub/mergebot/internal/domain"
)

const secret = "segredo"

type recordingQueue struct{ ids []domain.PRID }

func (q *recordingQueue) Add(id domain.PRID) { q.ids = append(q.ids, id) }

type countingSweeper struct{ calls int }

func (s *countingSweeper) Trigger() { s.calls++ }

type fixture struct {
	handler *webhook.Handler
	queue   *recordingQueue
	sweeper *countingSweeper
}

func newFixture() fixture {
	queue, sweeper := &recordingQueue{}, &countingSweeper{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return fixture{
		handler: webhook.NewHandler(secret, memory.NewDeliveries(), queue, sweeper, logger),
		queue:   queue,
		sweeper: sweeper,
	}
}

func (f fixture) send(body, signature, delivery string) int {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/bitbucket", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature", signature)
	req.Header.Set("X-Request-UUID", delivery)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec.Code
}

func sign(body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestRejectsForgedSignature(t *testing.T) {
	f := newFixture()
	body := `{"pullrequest":{"id":1}}`
	if code := f.send(body, sign(`{"pullrequest":{"id":2}}`), "d1"); code != http.StatusUnauthorized {
		t.Fatalf("esperava 401, veio %d", code)
	}
	if len(f.queue.ids) != 0 {
		t.Fatal("aviso forjado não pode enfileirar nada")
	}
}

func TestEnqueuesPullRequestOnce(t *testing.T) {
	f := newFixture()
	body := `{"pullrequest":{"id":42}}`
	first := f.send(body, sign(body), "d1")
	second := f.send(body, sign(body), "d1")
	if first != http.StatusAccepted || second != http.StatusOK {
		t.Fatalf("esperava 202 e depois 200, veio %d e %d", first, second)
	}
	if len(f.queue.ids) != 1 || f.queue.ids[0] != 42 {
		t.Fatalf("esperava o PR 42 uma vez na fila, veio %v", f.queue.ids)
	}
}

func TestEventWithoutPullRequestTriggersSweep(t *testing.T) {
	f := newFixture()
	body := `{"commit_status":{"state":"SUCCESSFUL"}}`
	if code := f.send(body, sign(body), "d2"); code != http.StatusAccepted {
		t.Fatalf("esperava 202, veio %d", code)
	}
	if f.sweeper.calls != 1 || len(f.queue.ids) != 0 {
		t.Fatalf("esperava uma varredura e fila vazia, veio %d varreduras e %v", f.sweeper.calls, f.queue.ids)
	}
}

func TestGitHubWebhookScopesAndDeduplicatesDeliveries(t *testing.T) {
	queue, sweeper := &recordingQueue{}, &countingSweeper{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := webhook.NewGitHubHandler(secret, "acme/repo", 7, memory.NewDeliveries(), queue, sweeper, logger)
	const body = `{"repository":{"full_name":"acme/repo"},"installation":{"id":7},"pull_request":{"number":42}}`
	tests := []struct {
		event, delivery, body, signature string
		want                             int
	}{
		{"pull_request_review", "d1", body, "sha256=deadbeef", http.StatusUnauthorized},
		{"pull_request_review", "d1", strings.Replace(body, "acme/repo", "other/repo", 1), "", http.StatusNoContent},
		{"pull_request_review", "d1", strings.Replace(body, "7", "8", 1), "", http.StatusNoContent},
		{"pull_request_review", "d1", body, "", http.StatusAccepted},
		{"pull_request_review", "d1", body, "", http.StatusOK},
		{"check_run", "d2", strings.Replace(body, `"pull_request":{"number":42}`, `"action":"completed"`, 1), "", http.StatusAccepted},
	}
	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(tc.body))
		signature := tc.signature
		if signature == "" {
			signature = sign(tc.body)
		}
		req.Header.Set("X-Hub-Signature-256", signature)
		req.Header.Set("X-GitHub-Delivery", tc.delivery)
		req.Header.Set("X-GitHub-Event", tc.event)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s %s: esperava %d, veio %d", tc.event, tc.delivery, tc.want, rec.Code)
		}
	}
	if len(queue.ids) != 1 || queue.ids[0] != 42 || sweeper.calls != 1 {
		t.Fatalf("esperava PR 42 uma vez e uma varredura, vieram %v e %d", queue.ids, sweeper.calls)
	}
}
