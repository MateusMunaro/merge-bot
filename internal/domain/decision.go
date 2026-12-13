package domain

type Rule interface {
	ID() RuleID
	Evaluate(Snapshot) Verdict
}

type Policy struct {
	Version string
	Rules   []Rule
}

const RulePolicyNotEmpty RuleID = "R-POLICY-NOT-EMPTY"

type State string

const (
	StateReady   State = "READY"
	StateWaiting State = "WAITING"
	StateHeld    State = "HELD"
	StateIgnored State = "IGNORED"
)

var stateByOutcome = map[Outcome]State{
	OutcomePass:   StateReady,
	OutcomeWait:   StateWaiting,
	OutcomeHold:   StateHeld,
	OutcomeIgnore: StateIgnored,
}

type Action string

const (
	ActionNone  Action = "NONE"
	ActionMerge Action = "MERGE"
)

type Decision struct {
	PullRequest   PullRequest `json:"pullRequest"`
	PolicyVersion string      `json:"policyVersion"`
	Verdicts      []Verdict   `json:"verdicts"`
	State         State       `json:"state"`
	Action        Action      `json:"action"`
}

func Decide(s Snapshot, p Policy) Decision {
	verdicts := evaluate(s, p)
	state := stateByOutcome[worstOutcome(verdicts)]
	return Decision{
		PullRequest:   s.PullRequest,
		PolicyVersion: p.Version,
		Verdicts:      verdicts,
		State:         state,
		Action:        actionFor(state),
	}
}

func (d Decision) Blocking() []Verdict {
	blocking := make([]Verdict, 0, len(d.Verdicts))
	for _, v := range d.Verdicts {
		if v.Outcome.Normalized() != OutcomePass {
			blocking = append(blocking, v)
		}
	}
	return blocking
}

func evaluate(s Snapshot, p Policy) []Verdict {
	if len(p.Rules) == 0 {
		return []Verdict{Hold(RulePolicyNotEmpty, "a política não tem regras")}
	}
	verdicts := make([]Verdict, 0, len(p.Rules))
	for _, rule := range p.Rules {
		verdicts = append(verdicts, rule.Evaluate(s))
	}
	return verdicts
}

func worstOutcome(verdicts []Verdict) Outcome {
	worst := OutcomePass
	for _, v := range verdicts {
		if v.Outcome.Severity() > worst.Severity() {
			worst = v.Outcome.Normalized()
		}
	}
	return worst
}

func actionFor(state State) Action {
	if state == StateReady {
		return ActionMerge
	}
	return ActionNone
}
