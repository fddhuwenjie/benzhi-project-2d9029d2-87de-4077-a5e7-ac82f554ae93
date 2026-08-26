package domain

import "time"

type RoundStatus string

const (
	StatusDraft                RoundStatus = "draft"
	StatusPublished            RoundStatus = "published"
	StatusAwaitingConfirmation RoundStatus = "awaiting_confirmation"
	StatusRemediation          RoundStatus = "remediation"
	StatusAwaitingReview       RoundStatus = "awaiting_review"
	StatusClosed               RoundStatus = "closed"
)

type Assessment string

const (
	AssessmentPass      Assessment = "within_tolerance"
	AssessmentDeviation Assessment = "deviation"
)

type DeviationStatus string

const (
	DeviationPending     DeviationStatus = "pending_confirmation"
	DeviationAnalyzing   DeviationStatus = "analyzing"
	DeviationExecuting   DeviationStatus = "executing"
	DeviationRetestReady DeviationStatus = "retest_ready"
	DeviationReviewReady DeviationStatus = "review_ready"
	DeviationVerified    DeviationStatus = "verified"
	DeviationDismissed   DeviationStatus = "no_deviation"
)

type ReviewDecision string

const (
	ReviewApproved ReviewDecision = "approved"
	ReviewRejected ReviewDecision = "rejected"
)

type Baseline struct {
	TargetValue float64   `json:"target_value"`
	Tolerance   float64   `json:"tolerance"`
	Unit        string    `json:"unit"`
	SampleCode  string    `json:"sample_code"`
	Deadline    time.Time `json:"submission_deadline"`
	FrozenAt    time.Time `json:"frozen_at"`
}

type ResultSubmission struct {
	ID               string     `json:"id"`
	RoundID          string     `json:"round_id"`
	MeasuredValue    float64    `json:"measured_value"`
	Unit             string     `json:"unit"`
	MethodNote       string     `json:"method_note"`
	SubmittedBy      string     `json:"submitted_by"`
	SubmittedAt      time.Time  `json:"submitted_at"`
	DeviationValue   float64    `json:"deviation_value"`
	Assessment       Assessment `json:"assessment"`
	Version          int        `json:"version"`
	CorrectionReason string     `json:"correction_reason,omitempty"`
}

type DeviationMetrics struct {
	AbsoluteDeviation float64 `json:"absolute_deviation"`
	Exceedance        float64 `json:"exceedance"`
	ToleranceRatio    float64 `json:"tolerance_ratio"`
	SuggestedSeverity string  `json:"suggested_severity"`
}

type RootCauses struct {
	Personnel   string `json:"personnel"`
	Equipment   string `json:"equipment"`
	Method      string `json:"method"`
	Environment string `json:"environment"`
	Conclusion  string `json:"conclusion"`
}

type ActionItem struct {
	ID              string               `json:"id"`
	Description     string               `json:"description"`
	Required        bool                 `json:"required"`
	Completed       bool                 `json:"completed"`
	CompletedAt     time.Time            `json:"completed_at,omitempty"`
	EvidenceRef     string               `json:"evidence_ref,omitempty"`
	CompletedBy     string               `json:"completed_by,omitempty"`
	Owner           string               `json:"owner,omitempty"`
	EvidenceHistory []EvidenceCorrection `json:"evidence_history,omitempty"`
}

type EvidenceCorrection struct {
	PreviousRef string    `json:"previous_ref"`
	NewRef      string    `json:"new_ref"`
	Reason      string    `json:"reason"`
	CorrectedBy string    `json:"corrected_by"`
	CorrectedAt time.Time `json:"corrected_at"`
}

type ReviewIssue struct {
	ID             string    `json:"id"`
	Category       string    `json:"category"`
	Description    string    `json:"description"`
	RequiresAction bool      `json:"requires_action"`
	Response       string    `json:"response,omitempty"`
	RespondedBy    string    `json:"responded_by,omitempty"`
	RespondedAt    time.Time `json:"responded_at,omitempty"`
}

type RetestRound struct {
	Number         int            `json:"number"`
	MeasuredValue  float64        `json:"measured_value"`
	Unit           string         `json:"unit"`
	MethodNote     string         `json:"method_note"`
	RetestedBy     string         `json:"retested_by"`
	RetestedAt     time.Time      `json:"retested_at"`
	DeviationValue float64        `json:"deviation_value"`
	Assessment     Assessment     `json:"assessment"`
	Decision       ReviewDecision `json:"decision,omitempty"`
	ReviewNote     string         `json:"review_note,omitempty"`
	ReviewedBy     string         `json:"reviewed_by,omitempty"`
	ReviewedAt     time.Time      `json:"reviewed_at,omitempty"`
	Issues         []ReviewIssue  `json:"issues,omitempty"`
}

type DeviationCase struct {
	ID               string           `json:"id"`
	RoundID          string           `json:"round_id"`
	Severity         string           `json:"severity"`
	ConfirmationNote string           `json:"confirmation_note"`
	ConfirmedBy      string           `json:"confirmed_by"`
	ConfirmedAt      time.Time        `json:"confirmed_at"`
	RootCauses       RootCauses       `json:"root_causes"`
	ActionOwner      string           `json:"action_owner"`
	ActionDueAt      time.Time        `json:"action_due_at"`
	ActionItems      []ActionItem     `json:"action_items"`
	EvidenceRefs     []string         `json:"evidence_refs"`
	RetestValue      *float64         `json:"retest_value,omitempty"`
	RetestUnit       string           `json:"retest_unit,omitempty"`
	RetestMethod     string           `json:"retest_method,omitempty"`
	RetestedBy       string           `json:"retested_by,omitempty"`
	RetestedAt       time.Time        `json:"retested_at,omitempty"`
	RetestDeviation  *float64         `json:"retest_deviation,omitempty"`
	ReviewDecision   ReviewDecision   `json:"review_decision,omitempty"`
	ReviewNote       string           `json:"review_note,omitempty"`
	ReviewedBy       string           `json:"reviewed_by,omitempty"`
	ReviewedAt       time.Time        `json:"reviewed_at,omitempty"`
	Status           DeviationStatus  `json:"status"`
	Metrics          DeviationMetrics `json:"metrics"`
	PlanVersion      int              `json:"plan_version,omitempty"`
	RetestRounds     []RetestRound    `json:"retest_rounds,omitempty"`
}

type ArchiveSummary struct {
	RoundID          string    `json:"round_id"`
	RoundTitle       string    `json:"round_title"`
	SampleCode       string    `json:"sample_code"`
	FinalRevision    int64     `json:"final_revision"`
	InitialValue     float64   `json:"initial_value"`
	InitialDeviation float64   `json:"initial_deviation"`
	RetestValue      *float64  `json:"retest_value,omitempty"`
	Decision         string    `json:"decision"`
	ActionCount      int       `json:"action_count"`
	EvidenceCount    int       `json:"evidence_count"`
	ClosedBy         string    `json:"closed_by"`
	ClosedAt         time.Time `json:"closed_at"`
	Digest           string    `json:"digest"`
	RetestCount      int       `json:"retest_count"`
	ReviewDecisions  []string  `json:"review_decisions,omitempty"`
	FinalRetestRound int       `json:"final_retest_round,omitempty"`
}

type ProficiencyRound struct {
	ID                 string             `json:"id"`
	Title              string             `json:"title"`
	Analyte            string             `json:"analyte"`
	TargetValue        float64            `json:"target_value"`
	Tolerance          float64            `json:"tolerance"`
	Unit               string             `json:"unit"`
	SampleCode         string             `json:"sample_code"`
	SubmissionDeadline time.Time          `json:"submission_deadline"`
	Status             RoundStatus        `json:"status"`
	Revision           int64              `json:"revision"`
	CreatedAt          time.Time          `json:"created_at"`
	UpdatedAt          time.Time          `json:"updated_at"`
	ClosedAt           time.Time          `json:"closed_at,omitempty"`
	Baseline           *Baseline          `json:"baseline,omitempty"`
	Submission         *ResultSubmission  `json:"submission,omitempty"`
	ResultVersions     []ResultSubmission `json:"result_versions,omitempty"`
	Deviation          *DeviationCase     `json:"deviation,omitempty"`
	Archive            *ArchiveSummary    `json:"archive,omitempty"`
}

type AuditEvent struct {
	EventID    string            `json:"event_id"`
	RoundID    string            `json:"round_id"`
	EventType  string            `json:"event_type"`
	Actor      string            `json:"actor"`
	RequestID  string            `json:"request_id"`
	FromStatus RoundStatus       `json:"from_status"`
	ToStatus   RoundStatus       `json:"to_status"`
	Revision   int64             `json:"revision"`
	OccurredAt time.Time         `json:"occurred_at"`
	Details    map[string]string `json:"details,omitempty"`
}
