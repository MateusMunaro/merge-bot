package fakebitbucket

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const (
	EventPullRequestUpdated   = "pullrequest:updated"
	EventPullRequestFulfilled = "pullrequest:fulfilled"
	EventCommitStatusUpdated  = "repo:commit_status_updated"
)

type Emitter interface {
	Emit(ctx context.Context, event string, prID int64) error
}

type SilentEmitter struct{}

func (SilentEmitter) Emit(context.Context, string, int64) error { return nil }

type HTTPEmitter struct {
	url    string
	secret []byte
	client *http.Client
	logger *slog.Logger
}

func NewHTTPEmitter(url, secret string, logger *slog.Logger) *HTTPEmitter {
	return &HTTPEmitter{url: url, secret: []byte(secret), client: &http.Client{Timeout: 5 * time.Second}, logger: logger}
}

func (e *HTTPEmitter) Emit(ctx context.Context, event string, prID int64) error {
	body, err := json.Marshal(payloadFor(prID))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Event-Key", event)
	req.Header.Set("X-Request-UUID", newID())
	req.Header.Set("X-Hub-Signature", "sha256="+e.sign(body))
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("bot respondeu %d ao aviso %s", resp.StatusCode, event)
	}
	e.logger.InfoContext(ctx, "aviso enviado", "event", event, "pr", prID)
	return nil
}

func (e *HTTPEmitter) sign(body []byte) string {
	mac := hmac.New(sha256.New, e.secret)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func payloadFor(prID int64) map[string]any {
	if prID == 0 {
		return map[string]any{"commit_status": map[string]string{"state": "SUCCESSFUL"}}
	}
	return map[string]any{"pullrequest": map[string]int64{"id": prID}}
}

func newID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
