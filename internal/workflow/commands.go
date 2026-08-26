package workflow

import (
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type CommandMeta struct {
	ExpectedRevision int64  `json:"expected_revision"`
	RequestID        string `json:"request_id"`
	Actor            string `json:"actor"`
}

type CreateRoundCommand struct {
	RequestID          string    `json:"request_id"`
	Actor              string    `json:"actor"`
	Title              string    `json:"title"`
	Analyte            string    `json:"analyte"`
	TargetValue        float64   `json:"target_value"`
	Tolerance          float64   `json:"tolerance"`
	Unit               string    `json:"unit"`
	SampleCode         string    `json:"sample_code"`
	SubmissionDeadline time.Time `json:"submission_deadline"`
}

type SubmitResultCommand struct {
	CommandMeta
	MeasuredValue float64 `json:"measured_value"`
	Unit          string  `json:"unit"`
	MethodNote    string  `json:"method_note"`
}

type ReviseRoundCommand struct {
	CommandMeta
	Title              string    `json:"title"`
	Analyte            string    `json:"analyte"`
	TargetValue        float64   `json:"target_value"`
	Tolerance          float64   `json:"tolerance"`
	Unit               string    `json:"unit"`
	SampleCode         string    `json:"sample_code"`
	SubmissionDeadline time.Time `json:"submission_deadline"`
}

type CorrectResultCommand struct {
	SubmitResultCommand
	CorrectionReason string `json:"correction_reason"`
}

type ConfirmDeviationCommand struct {
	CommandMeta
	Severity string `json:"severity"`
	Note     string `json:"confirmation_note"`
}

type PlanActionInput struct {
	ID          string `json:"id,omitempty"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Owner       string `json:"owner,omitempty"`
}

type AnalysisPlanCommand struct {
	CommandMeta
	RootCauses  domain.RootCauses `json:"root_causes"`
	ActionOwner string            `json:"action_owner"`
	ActionDueAt time.Time         `json:"action_due_at"`
	ActionItems []PlanActionInput `json:"action_items"`
}

type ChangePlanCommand struct {
	CommandMeta
	RootCauses      domain.RootCauses `json:"root_causes"`
	ActionOwner     string            `json:"action_owner"`
	ActionDueAt     time.Time         `json:"action_due_at"`
	ActionItems     []PlanActionInput `json:"action_items"`
	ChangeReason    string            `json:"change_reason"`
	ExtensionReason string            `json:"extension_reason,omitempty"`
}

type CompleteActionCommand struct {
	CommandMeta
	ActionItemID string `json:"action_item_id"`
	EvidenceRef  string `json:"evidence_ref"`
}

type CorrectEvidenceCommand struct {
	CommandMeta
	ActionItemID string `json:"action_item_id"`
	EvidenceRef  string `json:"evidence_ref"`
	Reason       string `json:"reason"`
}

type RespondIssueCommand struct {
	CommandMeta
	IssueID  string `json:"issue_id"`
	Response string `json:"response"`
}

type RetestCommand struct {
	CommandMeta
	MeasuredValue float64 `json:"measured_value"`
	Unit          string  `json:"unit"`
	MethodNote    string  `json:"method_note"`
}

type ReviewCommand struct {
	CommandMeta
	Decision domain.ReviewDecision `json:"decision"`
	Note     string                `json:"review_note"`
	Issues   []ReviewIssueInput    `json:"issues,omitempty"`
}

type ReviewIssueInput struct {
	Category       string `json:"category"`
	Description    string `json:"description"`
	RequiresAction bool   `json:"requires_action"`
}

type CloseCommand struct {
	CommandMeta
}

type Result struct {
	Round  *domain.ProficiencyRound `json:"round"`
	Replay bool                     `json:"idempotent_replay"`
}
