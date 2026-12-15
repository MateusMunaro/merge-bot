package domain

import (
	"slices"
	"sort"
)

// Children devolve os filhos diretos de parentBranch que o bot promove, do mais antigo ao mais novo.
func Children(parentBranch string, open []PullRequest) []PullRequest {
	children := make([]PullRequest, 0)
	for _, pr := range open {
		if pr.Promotable() && pr.DestinationBranch == parentBranch {
			children = append(children, pr)
		}
	}
	sort.Slice(children, func(i, j int) bool { return children[i].ID < children[j].ID })
	return children
}

// Actionable separa os PRs em que o bot pode fazer algo agora: os que apontam para o alvo e os que
// apontam para uma branch sem PR aberto, cujo pai pode ter entrado. Rascunho e filho de pai aberto
// ficam de fora: para eles só um aviso novo muda alguma coisa.
func Actionable(open []PullRequest, target string) []PullRequest {
	sources := make(map[string]bool, len(open))
	for _, pr := range open {
		sources[pr.SourceBranch] = true
	}
	actionable := make([]PullRequest, 0, len(open))
	for _, pr := range open {
		if !pr.Draft && (pr.DestinationBranch == target || !sources[pr.DestinationBranch]) {
			actionable = append(actionable, pr)
		}
	}
	sort.Slice(actionable, func(i, j int) bool { return actionable[i].ID < actionable[j].ID })
	return actionable
}

// Carried devolve os PRs abertos cujo topo está entre os commits de pr: mergear pr levaria o
// conteúdo deles junto. Não conta o filho de pr, nem o PR com o mesmo topo, que leva a mesma coisa.
func Carried(pr PullRequest, commits []SHA, open []PullRequest) []PRID {
	carried := make([]PRID, 0)
	for _, other := range open {
		if other.ID == pr.ID || other.HeadSHA.Matches(pr.HeadSHA) || other.DestinationBranch == pr.SourceBranch {
			continue
		}
		if slices.ContainsFunc(commits, other.HeadSHA.Matches) {
			carried = append(carried, other.ID)
		}
	}
	slices.Sort(carried)
	return carried
}
