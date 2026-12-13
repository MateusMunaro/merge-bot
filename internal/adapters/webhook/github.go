package webhook

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

type githubPayload struct {
	Action      string `json:"action"`
	PullRequest struct {
		Number domain.PRID `json:"number"`
	} `json:"pull_request"`
	Repository struct {
		Name string `json:"full_name"`
	} `json:"repository"`
	Installation struct {
		ID int `json:"id"`
	} `json:"installation"`
}

func (h *Handler) handleGitHub(w http.ResponseWriter, r *http.Request, body []byte, event, delivery string) {
	if event == "ping" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var payload githubPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "corpo inválido", http.StatusBadRequest)
		return
	}
	if !strings.EqualFold(payload.Repository.Name, h.githubRepo) || payload.Installation.ID != h.installationID {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var id domain.PRID
	switch event {
	case "pull_request", "pull_request_review", "pull_request_review_comment", "pull_request_review_thread":
		id = payload.PullRequest.Number
	case "check_run", "check_suite", "workflow_run":
		if payload.Action != "completed" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if delivery == "" {
		http.Error(w, "entrega GitHub sem identificador", http.StatusBadRequest)
		return
	}
	if !h.acceptDelivery(w, r, delivery) {
		return
	}
	if id > 0 {
		h.queue.Add(id)
	} else {
		// Check events can omit PR associations, particularly for forks.
		h.sweeper.Trigger()
	}
	w.WriteHeader(http.StatusAccepted)
}
