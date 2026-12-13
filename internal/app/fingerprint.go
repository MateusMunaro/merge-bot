package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/makershub/mergebot/internal/domain"
)

func (r DecisionRecord) Fingerprint() string {
	return digest(struct {
		Mode          Mode             `json:"mode"`
		PolicyVersion string           `json:"policyVersion"`
		HeadSHA       domain.SHA       `json:"headSha"`
		Destination   string           `json:"destination"`
		PRState       domain.PRState   `json:"prState"`
		State         domain.State     `json:"state"`
		Result        Result           `json:"result"`
		Detail        string           `json:"detail"`
		Verdicts      []domain.Verdict `json:"verdicts"`
	}{
		Mode:          r.Mode,
		PolicyVersion: r.Decision.PolicyVersion,
		HeadSHA:       r.Decision.PullRequest.HeadSHA,
		Destination:   r.Decision.PullRequest.DestinationBranch,
		PRState:       r.Decision.PullRequest.State,
		State:         r.Decision.State,
		Result:        r.Result,
		Detail:        r.Detail,
		Verdicts:      r.Decision.Verdicts,
	})
}

func digest(v any) string {
	payload, err := json.Marshal(v)
	if err != nil {
		payload = []byte(err.Error())
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
