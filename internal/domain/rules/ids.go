package rules

import "github.com/makershub/mergebot/internal/domain"

const (
	IDOpenToTarget        domain.RuleID = "R-OPEN-TO-TARGET"
	IDGateGreenOnHead     domain.RuleID = "R-GATE-GREEN-ON-HEAD"
	IDIndependentReviewer domain.RuleID = "R-INDEPENDENT-REVIEWER"
	IDApprovalAfterPush   domain.RuleID = "R-APPROVAL-AFTER-PUSH"
	IDNoChangesRequested  domain.RuleID = "R-NO-CHANGES-REQUESTED"
	IDNoOpenTasks         domain.RuleID = "R-NO-OPEN-TASKS"
	IDNoSensitivePaths    domain.RuleID = "R-NO-SENSITIVE-PATHS"
	IDNoFailedMergeOnHead domain.RuleID = "R-NO-FAILED-MERGE-ON-HEAD"
	IDNoOpenDependency    domain.RuleID = "R-NO-OPEN-DEPENDENCY"
)
