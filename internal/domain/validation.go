package domain

import (
	"math"
	"strings"
	"time"
)

type RoundDraft struct {
	Title              string
	Analyte            string
	TargetValue        float64
	Tolerance          float64
	Unit               string
	SampleCode         string
	SubmissionDeadline time.Time
}

func ValidateRoundDraft(d RoundDraft, now time.Time) error {
	fields := map[string]string{}
	if strings.TrimSpace(d.Title) == "" {
		AddValidation(fields, "title", "轮次名称不能为空")
	}
	if strings.TrimSpace(d.Analyte) == "" {
		AddValidation(fields, "analyte", "检测项目不能为空")
	}
	if math.IsNaN(d.TargetValue) || math.IsInf(d.TargetValue, 0) {
		AddValidation(fields, "target_value", "目标值必须是有限数值")
	}
	if math.IsNaN(d.Tolerance) || math.IsInf(d.Tolerance, 0) || d.Tolerance <= 0 {
		AddValidation(fields, "tolerance", "允许偏差必须大于 0")
	}
	if strings.TrimSpace(d.Unit) == "" {
		AddValidation(fields, "unit", "单位不能为空")
	}
	if strings.TrimSpace(d.SampleCode) == "" {
		AddValidation(fields, "sample_code", "盲样编号不能为空")
	}
	if d.SubmissionDeadline.IsZero() || !d.SubmissionDeadline.After(now) {
		AddValidation(fields, "submission_deadline", "提交截止时间必须晚于当前时间")
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func ValidateResult(r *ProficiencyRound, value float64, unit, method, actor string, now time.Time) error {
	fields := map[string]string{}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		AddValidation(fields, "measured_value", "检测值必须是有限数值")
	}
	if strings.TrimSpace(unit) == "" || r.Baseline == nil || strings.TrimSpace(unit) != r.Baseline.Unit {
		AddValidation(fields, "unit", "检测单位必须与冻结基线一致")
	}
	if strings.TrimSpace(method) == "" {
		AddValidation(fields, "method_note", "方法说明不能为空")
	}
	if strings.TrimSpace(actor) == "" {
		AddValidation(fields, "submitted_by", "提交人不能为空")
	}
	if r.Baseline != nil && now.After(r.Baseline.Deadline) {
		AddValidation(fields, "submitted_at", "已超过结果提交截止时间")
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func Assess(value float64, baseline Baseline) (float64, Assessment) {
	deviation := value - baseline.TargetValue
	if math.Abs(deviation) <= baseline.Tolerance {
		return deviation, AssessmentPass
	}
	return deviation, AssessmentDeviation
}

func QuantifyDeviation(value float64, baseline Baseline) DeviationMetrics {
	absolute := math.Abs(value - baseline.TargetValue)
	exceedance := math.Max(0, absolute-baseline.Tolerance)
	ratio := absolute / baseline.Tolerance
	suggestion := "none"
	if ratio > 1 && ratio < 3 {
		suggestion = "minor"
	} else if ratio >= 3 {
		suggestion = "major"
	}
	return DeviationMetrics{AbsoluteDeviation: absolute, Exceedance: exceedance, ToleranceRatio: ratio, SuggestedSeverity: suggestion}
}

type EvidenceIssue struct {
	ActionItemID string `json:"action_item_id,omitempty"`
	Code         string `json:"code"`
	Message      string `json:"message"`
	Blocking     bool   `json:"blocking"`
}

func EvidenceIntegrity(items []ActionItem) []EvidenceIssue {
	issues := make([]EvidenceIssue, 0)
	refs := map[string]string{}
	for _, item := range items {
		ref := strings.TrimSpace(item.EvidenceRef)
		if item.Required && !item.Completed {
			issues = append(issues, EvidenceIssue{ActionItemID: item.ID, Code: "required_incomplete", Message: "必需措施尚未完成", Blocking: true})
		} else if item.Required && ref == "" {
			issues = append(issues, EvidenceIssue{ActionItemID: item.ID, Code: "evidence_missing", Message: "必需措施缺少证据", Blocking: true})
		} else if !item.Required && !item.Completed {
			issues = append(issues, EvidenceIssue{ActionItemID: item.ID, Code: "optional_pending", Message: "非必需措施仍待执行", Blocking: false})
		}
		if ref != "" {
			if previous, ok := refs[ref]; ok && previous != item.ID {
				issues = append(issues, EvidenceIssue{ActionItemID: item.ID, Code: "evidence_duplicate", Message: "证据编号与其他措施重复", Blocking: true})
			} else {
				refs[ref] = item.ID
			}
		}
	}
	return issues
}

func HasBlockingEvidenceIssues(items []ActionItem) bool {
	for _, issue := range EvidenceIntegrity(items) {
		if issue.Blocking {
			return true
		}
	}
	return false
}

func ValidSeverity(value string) bool {
	return value == "minor" || value == "major" || value == "none"
}

func AllRequiredEvidenceComplete(items []ActionItem) bool {
	return len(items) > 0 && !HasBlockingEvidenceIssues(items)
}
