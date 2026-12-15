package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const apiHost = "api.bitbucket.org"

// readOnlyTransport is the only way the simulation reaches the network. It refuses every
// method other than GET, so neither the bot's adapter nor this command can merge, comment,
// retarget or trigger anything. Successful answers are cached by URL, which keeps one run
// consistent and lets a rerun reuse what was already read.
type readOnlyTransport struct {
	base     http.RoundTripper
	user     string
	token    string
	cacheDir string
	slots    chan struct{}
	inflight singleflight.Group

	mu     sync.RWMutex
	memory map[string][]byte

	network   atomic.Int64
	hits      atomic.Int64
	refused   atomic.Int64
	nearLimit atomic.Bool
}

func newReadOnlyTransport(base http.RoundTripper, user, token, cacheDir string, parallel int) (*readOnlyTransport, error) {
	if cacheDir != "" {
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			return nil, err
		}
	}
	return &readOnlyTransport{
		base: base, user: user, token: token, cacheDir: cacheDir,
		slots: make(chan struct{}, parallel), memory: make(map[string][]byte),
	}, nil
}

type errWriteRefused struct {
	method, url string
}

func (e errWriteRefused) Error() string {
	return fmt.Sprintf("simulação somente leitura: %s %s recusado", e.method, e.url)
}

func (t *readOnlyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL.Host != apiHost {
		t.refused.Add(1)
		return nil, errWriteRefused{method: req.Method, url: req.URL.Redacted()}
	}
	key := req.URL.String()
	if body, ok := t.cached(key); ok {
		t.hits.Add(1)
		return okResponse(req, body), nil
	}
	value, err, _ := t.inflight.Do(key, func() (any, error) {
		if body, ok := t.cached(key); ok {
			return result{body: body}, nil
		}
		return t.fetch(req, key)
	})
	if err != nil {
		return nil, err
	}
	r := value.(result)
	if r.status != 0 {
		return &http.Response{
			StatusCode: r.status, Status: strconv.Itoa(r.status) + " " + http.StatusText(r.status),
			Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: r.header.Clone(),
			Body: io.NopCloser(bytes.NewReader(r.body)), Request: req,
		}, nil
	}
	return okResponse(req, r.body), nil
}

// result carries a non-zero status only for answers that were not cached.
type result struct {
	status int
	header http.Header
	body   []byte
}

func (t *readOnlyTransport) fetch(req *http.Request, key string) (result, error) {
	select {
	case t.slots <- struct{}{}:
	case <-req.Context().Done():
		return result{}, req.Context().Err()
	}
	defer func() { <-t.slots }()
	for attempt := 0; ; attempt++ {
		out := req.Clone(req.Context())
		out.Header.Del("Authorization")
		out.SetBasicAuth(t.user, t.token)
		resp, err := t.base.RoundTrip(out)
		if err != nil {
			return result{}, err
		}
		t.network.Add(1)
		if resp.Header.Get("X-RateLimit-NearLimit") == "true" && !t.nearLimit.Swap(true) {
			log.Print("a API avisou que o limite de requisições está perto do fim")
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return result{}, readErr
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && attempt < 6 {
			wait := retryDelay(resp, attempt)
			log.Printf("HTTP %d em %s, nova tentativa em %s", resp.StatusCode, req.URL.Path, wait)
			if err := sleep(req.Context(), wait); err != nil {
				return result{}, err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			// Redirects keep their Location so the client can follow them.
			return result{status: resp.StatusCode, header: resp.Header, body: body}, nil
		}
		t.store(key, body)
		return result{body: body}, nil
	}
}

func retryDelay(resp *http.Response, attempt int) time.Duration {
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return time.Duration(1<<attempt) * 2 * time.Second
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *readOnlyTransport) cached(key string) ([]byte, bool) {
	t.mu.RLock()
	body, ok := t.memory[key]
	t.mu.RUnlock()
	if ok || t.cacheDir == "" {
		return body, ok
	}
	body, err := os.ReadFile(t.cachePath(key))
	if err != nil {
		return nil, false
	}
	t.mu.Lock()
	t.memory[key] = body
	t.mu.Unlock()
	return body, true
}

func (t *readOnlyTransport) store(key string, body []byte) {
	t.mu.Lock()
	t.memory[key] = body
	t.mu.Unlock()
	if t.cacheDir != "" {
		if err := os.WriteFile(t.cachePath(key), body, 0o600); err != nil {
			log.Printf("não gravei o cache de %s: %v", key, err)
		}
	}
}

func (t *readOnlyTransport) cachePath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(t.cacheDir, hex.EncodeToString(sum[:])+".json")
}

func okResponse(req *http.Request, body []byte) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)), Request: req,
	}
}
