package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Bitbucket struct {
	BaseURL      string
	Workspace    string
	Repository   string
	Token        string
	GateSelector string
	Timeout      time.Duration
}

type Config struct {
	Provider          string
	HTTPAddr          string
	DatabaseURL       string
	Mode              string
	TargetBranch      string
	SensitivePatterns []string
	MinApprovals      int
	// MaxActivePipelines é o número de pipelines ativos a partir do qual o bot não inicia mais
	// gates. Zero não limita.
	MaxActivePipelines int
	WebhookSecret      string
	Workers            int
	SweepInterval      time.Duration
	LeaseTTL           time.Duration
	PendingTimeout     time.Duration
	RelayInterval      time.Duration
	LogLevel           string
	Bitbucket          Bitbucket
	GitHub             GitHub
}

type GitHub struct {
	Repository     string
	AppID          int
	InstallationID int
	PrivateKey     string
	RequiredChecks []string
	CheckApp       string
	MergeMethod    string
	Timeout        time.Duration
}

type reader struct {
	getenv func(string) string
	errs   []error
}

func Load(getenv func(string) string, defaultSensitive []string) (Config, error) {
	r := &reader{getenv: getenv}
	cfg := Config{
		Provider:           r.text("MERGEBOT_PROVIDER", "bitbucket"),
		HTTPAddr:           r.text("HTTP_ADDR", ":8080"),
		DatabaseURL:        r.required("DATABASE_URL"),
		Mode:               r.text("MERGEBOT_MODE", "shadow"),
		TargetBranch:       r.text("TARGET_BRANCH", "dev"),
		SensitivePatterns:  r.list("SENSITIVE_PATHS", defaultSensitive),
		MinApprovals:       r.integer("MIN_APPROVALS", 0),
		MaxActivePipelines: r.integer("MAX_ACTIVE_PIPELINES", 0),
		WebhookSecret:      r.required("WEBHOOK_SECRET"),
		Workers:            r.integer("WORKERS", 4),
		SweepInterval:      r.duration("SWEEP_INTERVAL", 5*time.Minute),
		LeaseTTL:           r.duration("LEASE_TTL", 10*time.Minute),
		PendingTimeout:     r.duration("PENDING_TIMEOUT", 15*time.Minute),
		RelayInterval:      r.duration("RELAY_INTERVAL", 5*time.Second),
		LogLevel:           r.text("LOG_LEVEL", "info"),
	}
	if cfg.MaxActivePipelines < 0 {
		r.errs = append(r.errs, fmt.Errorf("MAX_ACTIVE_PIPELINES inválido: %d", cfg.MaxActivePipelines))
	}
	if cfg.MaxActivePipelines > 0 && cfg.Provider != "bitbucket" {
		r.errs = append(r.errs, errors.New("MAX_ACTIVE_PIPELINES só funciona com o provider bitbucket"))
	}
	switch cfg.Provider {
	case "bitbucket":
		cfg.Bitbucket = Bitbucket{
			BaseURL:      r.text("BITBUCKET_BASE_URL", "https://api.bitbucket.org/2.0"),
			Workspace:    r.required("BITBUCKET_WORKSPACE"),
			Repository:   r.required("BITBUCKET_REPOSITORY"),
			Token:        r.required("BITBUCKET_TOKEN"),
			GateSelector: r.text("BITBUCKET_GATE_SELECTOR", ""),
			Timeout:      r.duration("BITBUCKET_TIMEOUT", 15*time.Second),
		}
	case "github":
		cfg.SensitivePatterns = r.list("SENSITIVE_PATHS", append(
			[]string{".github/workflows/**", ".github/actions/**"}, defaultSensitive...))
		cfg.GitHub = GitHub{
			Repository:     r.required("GITHUB_REPOSITORY"),
			AppID:          r.integer("GITHUB_APP_ID", 0),
			InstallationID: r.integer("GITHUB_INSTALLATION_ID", 0),
			PrivateKey:     r.required("GITHUB_PRIVATE_KEY"),
			RequiredChecks: r.list("GITHUB_REQUIRED_CHECKS", nil),
			CheckApp:       r.text("GITHUB_CHECK_APP", "github-actions"),
			MergeMethod:    r.text("GITHUB_MERGE_METHOD", "merge"),
			Timeout:        r.duration("GITHUB_TIMEOUT", 10*time.Second),
		}
	default:
		r.errs = append(r.errs, fmt.Errorf("MERGEBOT_PROVIDER inválido: %q", cfg.Provider))
	}
	return cfg, errors.Join(r.errs...)
}

func (r *reader) text(key, fallback string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return fallback
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		r.errs = append(r.errs, fmt.Errorf("%s é obrigatória", key))
	}
	return v
}

func (r *reader) integer(key string, fallback int) int {
	raw := r.text(key, "")
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %w", key, err))
	}
	return v
}

func (r *reader) duration(key string, fallback time.Duration) time.Duration {
	raw := r.text(key, "")
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %w", key, err))
	}
	return v
}

func (r *reader) list(key string, fallback []string) []string {
	raw := r.text(key, "")
	if raw == "" {
		return fallback
	}
	items := make([]string, 0)
	for _, item := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}
