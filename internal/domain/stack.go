package domain

import "sort"

type StepKind string

const (
	StepRetarget    StepKind = "RETARGET"
	StepTriggerGate StepKind = "TRIGGER_GATE"
)

type Step struct {
	Kind        StepKind
	PullRequest PullRequest
}

func Children(parentBranch string, open []PullRequest) []PullRequest {
	children := make([]PullRequest, 0)
	for _, pr := range open {
		if pr.IsOpen() && !pr.Draft && !pr.StackExcluded && pr.DestinationBranch == parentBranch {
			children = append(children, pr)
		}
	}
	sort.Slice(children, func(i, j int) bool { return children[i].ID < children[j].ID })
	return children
}

func PlanRetarget(parentBranch, target string, open []PullRequest) []Step {
	if parentBranch == target {
		return nil
	}
	children := Children(parentBranch, open)
	steps := make([]Step, 0, 2*len(children))
	for _, child := range children {
		retargeted := child
		retargeted.DestinationBranch = target
		steps = append(steps,
			Step{Kind: StepRetarget, PullRequest: retargeted},
			Step{Kind: StepTriggerGate, PullRequest: retargeted},
		)
	}
	return steps
}
