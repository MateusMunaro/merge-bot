package domain

type RuleID string

type Outcome string

const (
	OutcomePass   Outcome = "PASS"
	OutcomeWait   Outcome = "WAIT"
	OutcomeHold   Outcome = "HOLD"
	OutcomeIgnore Outcome = "IGNORE"
)

var outcomeSeverity = map[Outcome]int{
	OutcomePass:   0,
	OutcomeWait:   1,
	OutcomeHold:   2,
	OutcomeIgnore: 3,
}

func (o Outcome) Normalized() Outcome {
	if _, known := outcomeSeverity[o]; known {
		return o
	}
	return OutcomeHold
}

func (o Outcome) Severity() int {
	return outcomeSeverity[o.Normalized()]
}

type Verdict struct {
	Rule    RuleID  `json:"rule"`
	Outcome Outcome `json:"outcome"`
	Reason  string  `json:"reason,omitempty"`
}

func Pass(rule RuleID) Verdict {
	return Verdict{Rule: rule, Outcome: OutcomePass}
}

func Wait(rule RuleID, reason string) Verdict {
	return Verdict{Rule: rule, Outcome: OutcomeWait, Reason: reason}
}

func Hold(rule RuleID, reason string) Verdict {
	return Verdict{Rule: rule, Outcome: OutcomeHold, Reason: reason}
}

func Ignore(rule RuleID, reason string) Verdict {
	return Verdict{Rule: rule, Outcome: OutcomeIgnore, Reason: reason}
}
