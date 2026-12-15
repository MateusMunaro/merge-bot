package bitbucket

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Config struct {
	BaseURL      string
	Workspace    string
	Repository   string
	Token        string
	GateSelector string
	Timeout      time.Duration
}

type Client struct {
	http   *http.Client
	config Config
	// hashes guarda o hash inteiro de cada hash curto já resolvido. Um commit não muda, então a
	// resolução vale para sempre e poupa uma chamada por retrato.
	hashes sync.Map
}

func NewClient(config Config) *Client {
	return &Client{http: &http.Client{Timeout: config.Timeout}, config: config}
}

type StatusError struct {
	Method string
	URL    string
	Code   int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: status %d: %s", e.Method, e.URL, e.Code, e.Body)
}

const maxPages = 20

func (c *Client) repoURL(path string, query url.Values) string {
	u := strings.TrimRight(c.config.BaseURL, "/") + "/repositories/" +
		url.PathEscape(c.config.Workspace) + "/" + url.PathEscape(c.config.Repository) + "/" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

func (c *Client) send(ctx context.Context, method, target string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.config.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.http.Do(req)
}

func (c *Client) call(ctx context.Context, method, target string, body, out any) error {
	resp, err := c.send(ctx, method, target, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(method, target, resp)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func statusError(method, target string, resp *http.Response) error {
	const maxBody = 2048
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return &StatusError{Method: method, URL: target, Code: resp.StatusCode, Body: strings.TrimSpace(string(body))}
}

type page[T any] struct {
	Values []T    `json:"values"`
	Next   string `json:"next"`
}

func collect[T any](ctx context.Context, c *Client, target string) ([]T, error) {
	var all []T
	for i := 0; target != "" && i < maxPages; i++ {
		var p page[T]
		if err := c.call(ctx, http.MethodGet, target, nil, &p); err != nil {
			return nil, err
		}
		all = append(all, p.Values...)
		target = p.Next
	}
	return all, nil
}

func branchPath(branch string) string {
	segments := strings.Split(branch, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}
