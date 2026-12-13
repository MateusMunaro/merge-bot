package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/makershub/mergebot/internal/config"
)

type Client struct {
	config  config.GitHub
	baseURL string
	repoURL string
	owner   string
	repo    string
	http    *http.Client
	key     *rsa.PrivateKey

	tokenMu sync.Mutex
	token   installationToken
}

type installationToken struct {
	Value     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func NewClient(cfg config.GitHub) (*Client, error) {
	owner, repo, ok := strings.Cut(cfg.Repository, "/")
	if !ok || !validName(owner) || !validName(repo) {
		return nil, fmt.Errorf("GITHUB_REPOSITORY deve ser owner/repo")
	}
	if cfg.AppID <= 0 || cfg.InstallationID <= 0 {
		return nil, fmt.Errorf("GITHUB_APP_ID e GITHUB_INSTALLATION_ID devem ser inteiros positivos")
	}
	if len(cfg.RequiredChecks) == 0 {
		return nil, fmt.Errorf("GITHUB_REQUIRED_CHECKS precisa listar ao menos um check")
	}
	switch cfg.MergeMethod {
	case "merge", "squash", "rebase":
	default:
		return nil, fmt.Errorf("GITHUB_MERGE_METHOD deve ser merge, squash ou rebase")
	}
	if cfg.Timeout <= 0 {
		return nil, fmt.Errorf("GITHUB_TIMEOUT deve ser positivo")
	}
	block, _ := pem.Decode([]byte(cfg.PrivateKey))
	if block == nil {
		return nil, fmt.Errorf("GITHUB_PRIVATE_KEY deve conter a chave RSA em PEM")
	}
	key, err := rsaKey(block)
	if err != nil {
		return nil, err
	}
	const base = "https://api.github.com"
	return &Client{
		config: cfg, baseURL: base, repoURL: base + "/repos/" + owner + "/" + repo,
		owner: owner, repo: repo, key: key,
		http: &http.Client{
			Timeout: cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && strings.IndexFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r))
	}) == -1
}

func rsaKey(block *pem.Block) (*rsa.PrivateKey, error) {
	switch block.Type {
	case "RSA PRIVATE KEY":
		if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			return key, nil
		}
	case "PRIVATE KEY":
		if value, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			if key, ok := value.(*rsa.PrivateKey); ok {
				return key, nil
			}
		}
	}
	return nil, fmt.Errorf("GITHUB_PRIVATE_KEY contém uma chave RSA inválida")
}

func (c *Client) installationToken(ctx context.Context) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	now := time.Now()
	if c.token.ExpiresAt.After(now.Add(time.Minute)) {
		return c.token.Value, nil
	}
	jwt, err := c.appJWT(now)
	if err != nil {
		return "", err
	}
	endpoint := c.baseURL + "/app/installations/" + strconv.Itoa(c.config.InstallationID) + "/access_tokens"
	var token installationToken
	if _, err := c.request(ctx, http.MethodPost, endpoint, jwt, map[string][]string{"repositories": {c.repo}}, &token); err != nil {
		return "", fmt.Errorf("obter token da instalação GitHub: %w", err)
	}
	if token.Value == "" || !token.ExpiresAt.After(now) {
		return "", fmt.Errorf("GitHub retornou um token de instalação inválido")
	}
	c.token = token
	return token.Value, nil
}

func (c *Client) appJWT(now time.Time) (string, error) {
	claims, err := json.Marshal(struct {
		Issuer int   `json:"iss"`
		Issued int64 `json:"iat"`
		Expiry int64 `json:"exp"`
	}{c.config.AppID, now.Add(-time.Minute).Unix(), now.Add(8 * time.Minute).Unix()})
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	unsigned := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + encode(signature), nil
}

type statusError struct {
	Code    int
	Message string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("API GitHub retornou HTTP %d: %s", e.Code, e.Message)
}

func (c *Client) request(ctx context.Context, method, endpoint, token string, input, output any) (http.Header, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var details struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&details)
		return resp.Header, &statusError{Code: resp.StatusCode, Message: details.Message}
	}
	if output == nil {
		_, err = io.Copy(io.Discard, resp.Body)
	} else {
		err = json.NewDecoder(resp.Body).Decode(output)
	}
	return resp.Header, err
}

func (c *Client) call(ctx context.Context, method, endpoint string, input, output any) (http.Header, error) {
	token, err := c.installationToken(ctx)
	if err != nil {
		return nil, err
	}
	return c.request(ctx, method, endpoint, token, input, output)
}

func collect[T any](query url.Values, fetch func(string) ([]T, http.Header, error)) ([]T, error) {
	query.Set("per_page", "100")
	var result []T
	for page := 1; ; page++ {
		query.Set("page", strconv.Itoa(page))
		items, headers, err := fetch("?" + query.Encode())
		if err != nil {
			return nil, err
		}
		result = append(result, items...)
		if !strings.Contains(headers.Get("Link"), `rel="next"`) {
			return result, nil
		}
	}
}

func list[T any](ctx context.Context, c *Client, endpoint string, query url.Values) ([]T, error) {
	return collect(query, func(suffix string) ([]T, http.Header, error) {
		var page []T
		headers, err := c.call(ctx, http.MethodGet, endpoint+suffix, nil, &page)
		return page, headers, err
	})
}
