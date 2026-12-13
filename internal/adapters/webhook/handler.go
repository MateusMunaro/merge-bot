package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

const (
	signatureHeader = "X-Hub-Signature"
	deliveryHeader  = "X-Request-UUID"
	eventHeader     = "X-Event-Key"
	maxBodyBytes    = 1 << 20
)

type DeliveryRegistry interface {
	Register(ctx context.Context, deliveryID string) (bool, error)
}

type Enqueuer interface {
	Add(id domain.PRID)
}

type SweepTrigger interface {
	Trigger()
}

type Handler struct {
	secret         []byte
	deliveries     DeliveryRegistry
	queue          Enqueuer
	sweeper        SweepTrigger
	logger         *slog.Logger
	githubRepo     string
	installationID int
}

func NewHandler(secret string, deliveries DeliveryRegistry, queue Enqueuer, sweeper SweepTrigger, logger *slog.Logger) *Handler {
	return &Handler{secret: []byte(secret), deliveries: deliveries, queue: queue, sweeper: sweeper, logger: logger}
}

func NewGitHubHandler(secret, repository string, installationID int, deliveries DeliveryRegistry, queue Enqueuer, sweeper SweepTrigger, logger *slog.Logger) *Handler {
	h := NewHandler(secret, deliveries, queue, sweeper, logger)
	h.githubRepo = repository
	h.installationID = installationID
	return h
}

type payload struct {
	PullRequest *struct {
		ID int64 `json:"id"`
	} `json:"pullrequest"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, "corpo inválido", http.StatusBadRequest)
		return
	}
	signature, delivery, event := signatureHeader, deliveryHeader, eventHeader
	if h.githubRepo != "" {
		signature, delivery, event = "X-Hub-Signature-256", "X-GitHub-Delivery", "X-GitHub-Event"
	}
	if !h.validSignature(r.Header.Get(signature), body) {
		http.Error(w, "assinatura inválida", http.StatusUnauthorized)
		return
	}
	eventKey := r.Header.Get(event)
	if h.githubRepo != "" {
		h.handleGitHub(w, r, body, eventKey, r.Header.Get(delivery))
		return
	}
	if h.acceptDelivery(w, r, r.Header.Get(delivery)) {
		h.dispatch(r.Context(), eventKey, body)
		w.WriteHeader(http.StatusAccepted)
	}
}

func (h *Handler) acceptDelivery(w http.ResponseWriter, r *http.Request, delivery string) bool {
	fresh, err := h.register(r.Context(), delivery)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "falha ao registrar aviso", "error", err)
		http.Error(w, "falha interna", http.StatusInternalServerError)
		return false
	}
	if !fresh {
		w.WriteHeader(http.StatusOK)
		return false
	}
	return true
}

func (h *Handler) validSignature(header string, body []byte) bool {
	received, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	decoded, err := hex.DecodeString(received)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, h.secret)
	mac.Write(body)
	return hmac.Equal(decoded, mac.Sum(nil))
}

func (h *Handler) register(ctx context.Context, deliveryID string) (bool, error) {
	if deliveryID == "" {
		return true, nil
	}
	return h.deliveries.Register(ctx, deliveryID)
}

func (h *Handler) dispatch(ctx context.Context, event string, body []byte) {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil && !errors.Is(err, io.EOF) {
		h.logger.WarnContext(ctx, "aviso com corpo ilegível, disparando varredura", "event", event, "error", err)
		h.sweeper.Trigger()
		return
	}
	if p.PullRequest == nil || p.PullRequest.ID == 0 {
		h.logger.InfoContext(ctx, "aviso sem PR, disparando varredura", "event", event)
		h.sweeper.Trigger()
		return
	}
	h.logger.InfoContext(ctx, "aviso recebido", "event", event, "pr", p.PullRequest.ID)
	h.queue.Add(domain.PRID(p.PullRequest.ID))
}
