package fakebitbucket

import (
	"encoding/json"
	"net/http"
	"time"
)

func page(values []any) map[string]any {
	return map[string]any{"values": values, "pagelen": len(values)}
}

func userJSON(u User) map[string]string {
	return map[string]string{"uuid": u.UUID, "display_name": u.Name}
}

func endpointJSON(branch, commit string) map[string]any {
	return map[string]any{
		"branch": map[string]string{"name": branch},
		"commit": map[string]string{"hash": commit},
	}
}

func pullRequestJSON(pr PR) map[string]any {
	participants := make([]any, 0, len(pr.Participants))
	for _, p := range pr.Participants {
		var state any
		if p.State != "" {
			state = p.State
		}
		participants = append(participants, map[string]any{
			"user":     userJSON(p.User),
			"role":     p.Role,
			"approved": p.Approved,
			"state":    state,
		})
	}
	return map[string]any{
		"id":                  pr.ID,
		"title":               pr.Title,
		"state":               pr.State,
		"draft":               pr.Draft,
		"author":              userJSON(pr.Author),
		"source":              endpointJSON(pr.Source, shortHash(pr.Head)),
		"destination":         endpointJSON(pr.Destination, ""),
		"close_source_branch": pr.CloseSourceBranch,
		"participants":        participants,
	}
}

// shortHash imita a API de PRs do Bitbucket, que devolve o commit com 12 caracteres. Os
// pipelines vêm com o hash inteiro, e o filtro target.commit.hash só aceita o inteiro.
func shortHash(hash string) string {
	const short = 12
	if len(hash) <= short {
		return hash
	}
	return hash[:short]
}

func activityJSON(a Activity) map[string]any {
	switch a.Kind {
	case "approval":
		return map[string]any{"approval": map[string]any{"date": a.Date, "user": userJSON(a.User)}}
	default:
		return map[string]any{"update": map[string]any{
			"date": a.Date, "source": endpointJSON("", a.Commit), "destination": endpointJSON(a.Destination, ""),
		}}
	}
}

func pipelineJSON(p Pipeline, now time.Time) map[string]any {
	target := map[string]any{"commit": map[string]string{"hash": p.Commit}}
	if p.PRID != 0 {
		target["type"] = "pipeline_pullrequest_target"
		target["pullrequest"] = map[string]int64{"id": p.PRID}
		target["destination"] = p.Destination
		target["selector"] = map[string]string{"type": "pull-requests", "pattern": "**"}
	} else {
		target["type"] = "pipeline_ref_target"
		target["ref_name"] = p.RefName
		if p.Selector != "" {
			target["selector"] = map[string]string{"type": "custom", "pattern": p.Selector}
		}
	}
	state := stateJSON(p.State, p.Result)
	if p.runningAt(now) {
		state = stateJSON("IN_PROGRESS", "")
	}
	return map[string]any{
		"uuid":   p.UUID,
		"state":  state,
		"target": target,
	}
}

func stateJSON(name, result string) map[string]any {
	state := map[string]any{"name": name}
	if result != "" {
		state["result"] = map[string]string{"name": result}
	}
	return state
}

func stepsJSON(p Pipeline) []any {
	if p.FailedStep == "" {
		return []any{map[string]any{"name": "gate", "state": stateJSON(p.State, p.Result)}}
	}
	return []any{map[string]any{"name": p.FailedStep, "state": stateJSON("COMPLETED", "FAILED")}}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"type": "error", "error": map[string]string{"message": message}})
}
