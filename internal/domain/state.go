package domain

import (
	"fmt"
	"strings"
	"time"
)

func (r *ProficiencyRound) EnsureMutable() error {
	if r.Status == StatusClosed || r.Archive != nil {
		return ErrClosed
	}
	return nil
}

func (r *ProficiencyRound) RequireStatus(statuses ...RoundStatus) error {
	if err := r.EnsureMutable(); err != nil {
		return err
	}
	for _, status := range statuses {
		if r.Status == status {
			return nil
		}
	}
	return fmt.Errorf("%w：当前为 %s", ErrInvalidTransition, r.Status)
}

func (r *ProficiencyRound) Freeze(now time.Time) error {
	if err := r.RequireStatus(StatusDraft); err != nil {
		return err
	}
	draft := RoundDraft{r.Title, r.Analyte, r.TargetValue, r.Tolerance, r.Unit, r.SampleCode, r.SubmissionDeadline}
	if err := ValidateRoundDraft(draft, now); err != nil {
		return err
	}
	r.Baseline = &Baseline{
		TargetValue: r.TargetValue, Tolerance: r.Tolerance, Unit: r.Unit,
		SampleCode: r.SampleCode, Deadline: r.SubmissionDeadline, FrozenAt: now,
	}
	r.Status = StatusPublished
	return nil
}

func (r *ProficiencyRound) ReviseDraft(draft RoundDraft, now time.Time) error {
	if err := r.RequireStatus(StatusDraft); err != nil {
		return err
	}
	if err := ValidateRoundDraft(draft, now); err != nil {
		return err
	}
	r.Title = strings.TrimSpace(draft.Title)
	r.Analyte = strings.TrimSpace(draft.Analyte)
	r.TargetValue = draft.TargetValue
	r.Tolerance = draft.Tolerance
	r.Unit = strings.TrimSpace(draft.Unit)
	r.SampleCode = strings.TrimSpace(draft.SampleCode)
	r.SubmissionDeadline = draft.SubmissionDeadline.UTC()
	return nil
}

func (r *ProficiencyRound) SetResult(result ResultSubmission) error {
	if err := r.RequireStatus(StatusPublished); err != nil {
		return err
	}
	if r.Baseline == nil {
		return NewValidationError("baseline", "轮次尚未冻结判定基线")
	}
	result.Version = 1
	r.Submission = &result
	r.ResultVersions = append(r.ResultVersions, result)
	r.Deviation = &DeviationCase{
		ID: "dev-" + result.ID, RoundID: r.ID, Status: DeviationPending,
		Metrics: QuantifyDeviation(result.MeasuredValue, *r.Baseline),
	}
	r.Status = StatusAwaitingConfirmation
	return nil
}

func (r *ProficiencyRound) CorrectResult(value float64, unit, method, reason, actor string, now time.Time) error {
	if err := r.RequireStatus(StatusAwaitingConfirmation); err != nil {
		return err
	}
	if r.Submission == nil || r.Deviation == nil || r.Deviation.ConfirmedAt.IsZero() == false {
		return ErrInvalidTransition
	}
	if err := ValidateResult(r, value, unit, method, actor, now); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return NewValidationError("correction_reason", "更正原因不能为空")
	}
	deviation, assessment := Assess(value, *r.Baseline)
	corrected := ResultSubmission{
		ID: r.Submission.ID, RoundID: r.ID, MeasuredValue: value, Unit: strings.TrimSpace(unit),
		MethodNote: strings.TrimSpace(method), SubmittedBy: strings.TrimSpace(actor), SubmittedAt: now,
		DeviationValue: deviation, Assessment: assessment, Version: len(r.ResultVersions) + 1,
		CorrectionReason: strings.TrimSpace(reason),
	}
	r.Submission = &corrected
	r.ResultVersions = append(r.ResultVersions, corrected)
	r.Deviation.Metrics = QuantifyDeviation(value, *r.Baseline)
	return nil
}

func (r *ProficiencyRound) ConfirmDeviation(severity, note, actor string, now time.Time) error {
	if err := r.RequireStatus(StatusAwaitingConfirmation); err != nil {
		return err
	}
	fields := map[string]string{}
	if !ValidSeverity(severity) {
		AddValidation(fields, "severity", "偏差等级必须为 minor、major 或 none")
	}
	if strings.TrimSpace(note) == "" {
		AddValidation(fields, "confirmation_note", "确认依据不能为空")
	}
	if strings.TrimSpace(actor) == "" {
		AddValidation(fields, "actor", "确认人不能为空")
	}
	if severity == "none" && r.Submission != nil && r.Submission.Assessment == AssessmentDeviation {
		if len([]rune(strings.TrimSpace(note))) < 8 {
			AddValidation(fields, "confirmation_note", "无偏差结论需记录充分依据（至少 8 个字符）")
		}
	}
	if r.Deviation != nil {
		suggestion := r.Deviation.Metrics.SuggestedSeverity
		contradictory := (suggestion == "none" && severity == "major") || (suggestion == "major" && severity == "none")
		if contradictory && len([]rune(strings.TrimSpace(note))) < 16 {
			AddValidation(fields, "confirmation_note", "人工结论与量化建议明显不一致，需说明偏离依据（至少 16 个字符）")
		}
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	r.Deviation.Severity = severity
	r.Deviation.ConfirmationNote = strings.TrimSpace(note)
	r.Deviation.ConfirmedBy = strings.TrimSpace(actor)
	r.Deviation.ConfirmedAt = now
	if severity == "none" {
		r.Deviation.Status = DeviationDismissed
		r.Status = StatusAwaitingReview
	} else {
		r.Deviation.Status = DeviationAnalyzing
		r.Status = StatusRemediation
	}
	return nil
}

func (r *ProficiencyRound) SetAnalysisAndPlan(causes RootCauses, owner string, due time.Time, items []ActionItem, now time.Time) error {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return err
	}
	if r.Deviation == nil || r.Deviation.Status != DeviationAnalyzing {
		return ErrInvalidTransition
	}
	fields := map[string]string{}
	if strings.TrimSpace(causes.Conclusion) == "" {
		AddValidation(fields, "root_causes.conclusion", "根因结论不能为空")
	}
	if strings.TrimSpace(causes.Personnel) == "" && strings.TrimSpace(causes.Equipment) == "" && strings.TrimSpace(causes.Method) == "" && strings.TrimSpace(causes.Environment) == "" {
		AddValidation(fields, "root_causes", "人员、设备、方法、环境因素至少填写一项")
	}
	if strings.TrimSpace(owner) == "" {
		AddValidation(fields, "action_owner", "措施负责人不能为空")
	}
	if due.IsZero() || !due.After(now) {
		AddValidation(fields, "action_due_at", "措施期限必须晚于当前时间")
	}
	if len(items) == 0 {
		AddValidation(fields, "action_items", "至少需要一项纠正措施")
	}
	for i, item := range items {
		if strings.TrimSpace(item.Description) == "" {
			AddValidation(fields, fmt.Sprintf("action_items.%d.description", i), "措施内容不能为空")
		}
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	r.Deviation.RootCauses = causes
	r.Deviation.ActionOwner = strings.TrimSpace(owner)
	r.Deviation.ActionDueAt = due
	r.Deviation.ActionItems = items
	for i := range r.Deviation.ActionItems {
		if r.Deviation.ActionItems[i].Owner == "" {
			r.Deviation.ActionItems[i].Owner = strings.TrimSpace(owner)
		}
	}
	r.Deviation.PlanVersion++
	r.Deviation.Status = DeviationExecuting
	return nil
}

func (r *ProficiencyRound) CompleteAction(itemID, evidence string, now time.Time) error {
	return r.CompleteActionBy(itemID, evidence, "", now)
}

func (r *ProficiencyRound) CompleteActionBy(itemID, evidence, actor string, now time.Time) error {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return err
	}
	if r.Deviation == nil || r.Deviation.Status != DeviationExecuting {
		return ErrInvalidTransition
	}
	if strings.TrimSpace(evidence) == "" {
		return NewValidationError("evidence_ref", "执行证据不能为空")
	}
	for _, existing := range r.Deviation.ActionItems {
		if existing.ID != itemID && strings.TrimSpace(existing.EvidenceRef) == strings.TrimSpace(evidence) {
			return NewValidationError("evidence_ref", "该证据编号已绑定到其他措施")
		}
	}
	for i := range r.Deviation.ActionItems {
		item := &r.Deviation.ActionItems[i]
		if item.ID == itemID {
			if item.Completed {
				return NewValidationError("action_item_id", "措施已完成，如需修改证据请使用证据补正")
			}
			item.Completed = true
			item.CompletedAt = now
			item.EvidenceRef = strings.TrimSpace(evidence)
			item.CompletedBy = strings.TrimSpace(actor)
			r.Deviation.EvidenceRefs = appendUnique(r.Deviation.EvidenceRefs, item.EvidenceRef)
			return nil
		}
	}
	return NewValidationError("action_item_id", "未找到指定纠正措施")
}

func (r *ProficiencyRound) CorrectEvidence(itemID, evidence, reason, actor string, now time.Time) (string, error) {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return "", err
	}
	fields := map[string]string{}
	if strings.TrimSpace(evidence) == "" {
		AddValidation(fields, "evidence_ref", "新证据引用不能为空")
	}
	if strings.TrimSpace(reason) == "" {
		AddValidation(fields, "reason", "补正原因不能为空")
	}
	if len(fields) > 0 {
		return "", &ValidationError{Fields: fields}
	}
	for _, existing := range r.Deviation.ActionItems {
		if existing.ID != itemID && strings.TrimSpace(existing.EvidenceRef) == strings.TrimSpace(evidence) {
			return "", NewValidationError("evidence_ref", "该证据编号已绑定到其他措施")
		}
	}
	for i := range r.Deviation.ActionItems {
		item := &r.Deviation.ActionItems[i]
		if item.ID != itemID {
			continue
		}
		if !item.Completed {
			return "", NewValidationError("action_item_id", "只能补正已完成措施的证据")
		}
		old := item.EvidenceRef
		item.EvidenceRef = strings.TrimSpace(evidence)
		item.EvidenceHistory = append(item.EvidenceHistory, EvidenceCorrection{PreviousRef: old, NewRef: item.EvidenceRef, Reason: strings.TrimSpace(reason), CorrectedBy: strings.TrimSpace(actor), CorrectedAt: now})
		r.rebuildEvidenceRefs()
		return old, nil
	}
	return "", NewValidationError("action_item_id", "未找到指定纠正措施")
}

func (r *ProficiencyRound) SetRetest(value float64, unit, method, actor string, now time.Time) error {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return err
	}
	if r.Deviation == nil || r.Deviation.Status != DeviationExecuting {
		return ErrInvalidTransition
	}
	if !AllRequiredEvidenceComplete(r.Deviation.ActionItems) {
		return NewValidationError("evidence", "所有必需措施完成并登记证据后才能申请复测")
	}
	if len(r.Deviation.RetestRounds) > 0 {
		latest := r.Deviation.RetestRounds[len(r.Deviation.RetestRounds)-1]
		if latest.Decision == ReviewRejected {
			for _, issue := range latest.Issues {
				if strings.TrimSpace(issue.Response) == "" {
					return NewValidationError("review_issues", "所有退回问题回应后才能再次复测")
				}
			}
		}
	}
	if err := ValidateResult(r, value, unit, method, actor, now); err != nil {
		if validation, ok := err.(*ValidationError); ok {
			delete(validation.Fields, "submitted_at")
			if len(validation.Fields) == 0 {
				err = nil
			}
		}
		if err != nil {
			return err
		}
	}
	deviation, assessment := Assess(value, *r.Baseline)
	if assessment != AssessmentPass {
		return NewValidationError("retest_value", "复测结果仍超出冻结基线允许偏差")
	}
	r.Deviation.RetestValue = &value
	r.Deviation.RetestUnit = unit
	r.Deviation.RetestMethod = strings.TrimSpace(method)
	r.Deviation.RetestedBy = strings.TrimSpace(actor)
	r.Deviation.RetestedAt = now
	r.Deviation.RetestDeviation = &deviation
	r.Deviation.RetestRounds = append(r.Deviation.RetestRounds, RetestRound{
		Number: len(r.Deviation.RetestRounds) + 1, MeasuredValue: value, Unit: unit,
		MethodNote: strings.TrimSpace(method), RetestedBy: strings.TrimSpace(actor), RetestedAt: now,
		DeviationValue: deviation, Assessment: assessment,
	})
	r.Deviation.Status = DeviationReviewReady
	r.Status = StatusAwaitingReview
	return nil
}

func (r *ProficiencyRound) Review(decision ReviewDecision, note, reviewer string, now time.Time) error {
	return r.ReviewWithIssues(decision, note, reviewer, nil, now)
}

func (r *ProficiencyRound) ReviewWithIssues(decision ReviewDecision, note, reviewer string, issues []ReviewIssue, now time.Time) error {
	if err := r.RequireStatus(StatusAwaitingReview); err != nil {
		return err
	}
	fields := map[string]string{}
	if decision != ReviewApproved && decision != ReviewRejected {
		AddValidation(fields, "decision", "复核结论必须为 approved 或 rejected")
	}
	if strings.TrimSpace(note) == "" {
		AddValidation(fields, "review_note", "复核意见不能为空")
	}
	if strings.TrimSpace(reviewer) == "" {
		AddValidation(fields, "reviewer", "技术审核员不能为空")
	}
	if r.Deviation != nil && reviewer == r.Deviation.ActionOwner && r.Deviation.Severity != "none" {
		AddValidation(fields, "reviewer", "技术审核员必须独立于措施负责人")
	}
	if decision == ReviewRejected && len(issues) == 0 {
		AddValidation(fields, "issues", "复核退回时至少登记一项问题")
	}
	for i, issue := range issues {
		if strings.TrimSpace(issue.Category) == "" {
			AddValidation(fields, fmt.Sprintf("issues.%d.category", i), "问题类别不能为空")
		}
		if strings.TrimSpace(issue.Description) == "" {
			AddValidation(fields, fmt.Sprintf("issues.%d.description", i), "问题说明不能为空")
		}
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	r.Deviation.ReviewDecision = decision
	r.Deviation.ReviewNote = strings.TrimSpace(note)
	r.Deviation.ReviewedBy = strings.TrimSpace(reviewer)
	r.Deviation.ReviewedAt = now
	if len(r.Deviation.RetestRounds) > 0 {
		latest := &r.Deviation.RetestRounds[len(r.Deviation.RetestRounds)-1]
		latest.Decision, latest.ReviewNote, latest.ReviewedBy, latest.ReviewedAt = decision, strings.TrimSpace(note), strings.TrimSpace(reviewer), now
		latest.Issues = issues
	}
	if decision == ReviewRejected {
		if r.Deviation.Severity == "none" {
			r.Deviation.Status = DeviationPending
			r.Status = StatusAwaitingConfirmation
		} else {
			r.Deviation.Status = DeviationExecuting
			r.Status = StatusRemediation
		}
		return nil
	}
	r.Deviation.Status = DeviationVerified
	return nil
}

func (r *ProficiencyRound) RespondReviewIssue(issueID, response, actor string, now time.Time) error {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return err
	}
	if strings.TrimSpace(response) == "" {
		return NewValidationError("response", "问题回应不能为空")
	}
	if r.Deviation == nil || len(r.Deviation.RetestRounds) == 0 {
		return ErrInvalidTransition
	}
	latest := &r.Deviation.RetestRounds[len(r.Deviation.RetestRounds)-1]
	if latest.Decision != ReviewRejected {
		return ErrInvalidTransition
	}
	for i := range latest.Issues {
		if latest.Issues[i].ID == issueID {
			latest.Issues[i].Response = strings.TrimSpace(response)
			latest.Issues[i].RespondedBy = strings.TrimSpace(actor)
			latest.Issues[i].RespondedAt = now
			return nil
		}
	}
	return NewValidationError("issue_id", "未找到指定退回问题")
}

func (r *ProficiencyRound) SealArchive(actor string, now time.Time, finalRevision int64) error {
	if err := r.RequireStatus(StatusAwaitingReview); err != nil {
		return err
	}
	if r.Deviation == nil || r.Deviation.ReviewDecision != ReviewApproved || r.Deviation.Status != DeviationVerified {
		return NewValidationError("review", "技术复核通过后才能关闭轮次")
	}
	if r.Deviation.Severity != "none" && (r.Deviation.RetestValue == nil || !AllRequiredEvidenceComplete(r.Deviation.ActionItems)) {
		return NewValidationError("closure", "偏差复测及措施证据尚未全部核验")
	}
	if strings.TrimSpace(actor) == "" {
		return NewValidationError("actor", "关闭人不能为空")
	}
	summary := ArchiveSummary{
		RoundID: r.ID, RoundTitle: r.Title, SampleCode: r.SampleCode,
		FinalRevision: finalRevision, Decision: string(r.Deviation.ReviewDecision),
		ActionCount: len(r.Deviation.ActionItems), EvidenceCount: len(r.Deviation.EvidenceRefs),
		ClosedBy: strings.TrimSpace(actor), ClosedAt: now,
	}
	summary.RetestCount = len(r.Deviation.RetestRounds)
	for _, retest := range r.Deviation.RetestRounds {
		if retest.Decision != "" {
			summary.ReviewDecisions = append(summary.ReviewDecisions, string(retest.Decision))
		}
		if retest.Decision == ReviewApproved {
			summary.FinalRetestRound = retest.Number
		}
	}
	if r.Submission != nil {
		summary.InitialValue = r.Submission.MeasuredValue
		summary.InitialDeviation = r.Submission.DeviationValue
	}
	summary.RetestValue = r.Deviation.RetestValue
	digest, err := ComputeArchiveDigest(summary)
	if err != nil {
		return fmt.Errorf("生成归档摘要指纹: %w", err)
	}
	summary.Digest = digest
	r.Archive = &summary
	r.ClosedAt = now
	r.Status = StatusClosed
	return nil
}

func (r *ProficiencyRound) rebuildEvidenceRefs() {
	r.Deviation.EvidenceRefs = nil
	for _, item := range r.Deviation.ActionItems {
		if strings.TrimSpace(item.EvidenceRef) != "" {
			r.Deviation.EvidenceRefs = appendUnique(r.Deviation.EvidenceRefs, item.EvidenceRef)
		}
	}
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
