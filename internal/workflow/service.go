package workflow

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
)

type Service struct {
	repo  *store.Repository
	now   func() time.Time
	newID func(string) string
}

func New(repo *store.Repository) *Service {
	return &Service{repo: repo, now: time.Now, newID: randomID}
}

func NewWithClock(repo *store.Repository, now func() time.Time) *Service {
	service := New(repo)
	service.now = now
	return service
}

func (s *Service) Repository() *store.Repository {
	return s.repo
}

func (s *Service) ListRounds() []*domain.ProficiencyRound {
	return s.repo.List()
}

func (s *Service) GetRound(id string) (*domain.ProficiencyRound, error) {
	return s.repo.Get(id)
}

func (s *Service) CreateRound(cmd CreateRoundCommand) (Result, error) {
	now := s.now().UTC()
	if strings.TrimSpace(cmd.RequestID) == "" {
		return Result{}, domain.ErrRequestIDRequired
	}
	if strings.TrimSpace(cmd.Actor) == "" {
		return Result{}, domain.NewValidationError("actor", "建档人不能为空")
	}
	draft := domain.RoundDraft{
		Title: cmd.Title, Analyte: cmd.Analyte, TargetValue: cmd.TargetValue,
		Tolerance: cmd.Tolerance, Unit: cmd.Unit, SampleCode: cmd.SampleCode,
		SubmissionDeadline: cmd.SubmissionDeadline,
	}
	if err := domain.ValidateRoundDraft(draft, now); err != nil {
		return Result{}, err
	}
	roundID := "round-" + stableRequestSuffix(cmd.RequestID)
	seed := &domain.ProficiencyRound{
		ID: roundID, Title: strings.TrimSpace(cmd.Title), Analyte: strings.TrimSpace(cmd.Analyte),
		TargetValue: cmd.TargetValue, Tolerance: cmd.Tolerance, Unit: strings.TrimSpace(cmd.Unit),
		SampleCode: strings.TrimSpace(cmd.SampleCode), SubmissionDeadline: cmd.SubmissionDeadline.UTC(),
		Status: domain.StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	round, replay, err := s.repo.Transact(roundID, 0, cmd.RequestID, "round_created", commandFingerprint("round_created", cmd), strings.TrimSpace(cmd.Actor), s.newID("evt"), seed,
		func(next *domain.ProficiencyRound) (map[string]string, error) {
			next.UpdatedAt = now
			return map[string]string{"title": next.Title, "sample_code": next.SampleCode}, nil
		})
	return Result{Round: round, Replay: replay}, err
}

func (s *Service) Publish(roundID string, meta CommandMeta) (Result, error) {
	return s.change(roundID, meta, "round_published", meta, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.Freeze(now); err != nil {
			return nil, err
		}
		return map[string]string{
			"target_value": fmt.Sprintf("%g", round.Baseline.TargetValue),
			"tolerance":    fmt.Sprintf("%g", round.Baseline.Tolerance), "unit": round.Baseline.Unit,
			"sample_code": round.Baseline.SampleCode, "submission_deadline": round.Baseline.Deadline.Format(time.RFC3339),
		}, nil
	})
}

func (s *Service) ReviseRound(roundID string, cmd ReviseRoundCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "round_draft_revised", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		before := draftSummary(round)
		draft := domain.RoundDraft{Title: cmd.Title, Analyte: cmd.Analyte, TargetValue: cmd.TargetValue, Tolerance: cmd.Tolerance, Unit: cmd.Unit, SampleCode: cmd.SampleCode, SubmissionDeadline: cmd.SubmissionDeadline}
		if err := round.ReviseDraft(draft, now); err != nil {
			return nil, err
		}
		return changedFields(before, draftSummary(round)), nil
	})
}

func (s *Service) SubmitResult(roundID string, cmd SubmitResultCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "result_submitted", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.RequireStatus(domain.StatusPublished); err != nil {
			return nil, err
		}
		if err := domain.ValidateResult(round, cmd.MeasuredValue, cmd.Unit, cmd.MethodNote, cmd.Actor, now); err != nil {
			return nil, err
		}
		deviation, assessment := domain.Assess(cmd.MeasuredValue, *round.Baseline)
		result := domain.ResultSubmission{
			ID: s.newID("result"), RoundID: round.ID, MeasuredValue: cmd.MeasuredValue,
			Unit: strings.TrimSpace(cmd.Unit), MethodNote: strings.TrimSpace(cmd.MethodNote),
			SubmittedBy: strings.TrimSpace(cmd.Actor), SubmittedAt: now,
			DeviationValue: deviation, Assessment: assessment,
		}
		if err := round.SetResult(result); err != nil {
			return nil, err
		}
		return map[string]string{"measured_value": fmt.Sprintf("%g", cmd.MeasuredValue), "assessment": string(assessment)}, nil
	})
}

func (s *Service) CorrectResult(roundID string, cmd CorrectResultCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "result_corrected", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if round.Submission == nil {
			return nil, domain.ErrInvalidTransition
		}
		oldValue, oldUnit := round.Submission.MeasuredValue, round.Submission.Unit
		if err := round.CorrectResult(cmd.MeasuredValue, cmd.Unit, cmd.MethodNote, cmd.CorrectionReason, cmd.Actor, now); err != nil {
			return nil, err
		}
		return map[string]string{
			"old_value": fmt.Sprintf("%g", oldValue), "new_value": fmt.Sprintf("%g", cmd.MeasuredValue),
			"old_unit": oldUnit, "new_unit": strings.TrimSpace(cmd.Unit), "reason": strings.TrimSpace(cmd.CorrectionReason),
			"assessment": string(round.Submission.Assessment), "version": fmt.Sprintf("%d", round.Submission.Version),
		}, nil
	})
}

func (s *Service) ConfirmDeviation(roundID string, cmd ConfirmDeviationCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "deviation_confirmed", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.ConfirmDeviation(cmd.Severity, cmd.Note, cmd.Actor, now); err != nil {
			return nil, err
		}
		metrics := round.Deviation.Metrics
		return map[string]string{"severity": cmd.Severity, "basis": strings.TrimSpace(cmd.Note), "absolute_deviation": fmt.Sprintf("%g", metrics.AbsoluteDeviation), "exceedance": fmt.Sprintf("%g", metrics.Exceedance), "tolerance_ratio": fmt.Sprintf("%g", metrics.ToleranceRatio), "suggested_severity": metrics.SuggestedSeverity}, nil
	})
}

func (s *Service) SubmitAnalysisPlan(roundID string, cmd AnalysisPlanCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "analysis_plan_submitted", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		items := make([]domain.ActionItem, len(cmd.ActionItems))
		for i, input := range cmd.ActionItems {
			items[i] = domain.ActionItem{ID: s.newID("action"), Description: strings.TrimSpace(input.Description), Required: input.Required, Owner: strings.TrimSpace(input.Owner)}
		}
		if err := round.SetAnalysisAndPlan(cmd.RootCauses, cmd.ActionOwner, cmd.ActionDueAt, items, now); err != nil {
			return nil, err
		}
		return map[string]string{"action_owner": round.Deviation.ActionOwner, "action_count": fmt.Sprintf("%d", len(items))}, nil
	})
}

func (s *Service) ChangeAnalysisPlan(roundID string, cmd ChangePlanCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "analysis_plan_changed", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if round.Deviation == nil {
			return nil, domain.ErrInvalidTransition
		}
		oldOwner, oldDue := round.Deviation.ActionOwner, round.Deviation.ActionDueAt
		oldItems := map[string]domain.ActionItem{}
		for _, item := range round.Deviation.ActionItems {
			oldItems[item.ID] = item
		}
		items := make([]domain.ActionItem, len(cmd.ActionItems))
		added, modified, retained := 0, 0, 0
		for i, input := range cmd.ActionItems {
			id := input.ID
			if id == "" {
				id = s.newID("action")
			}
			items[i] = domain.ActionItem{ID: id, Description: strings.TrimSpace(input.Description), Required: input.Required, Owner: strings.TrimSpace(input.Owner)}
			if old, ok := oldItems[id]; ok {
				if old.Completed {
					items[i] = old
					retained++
				} else if old.Description != items[i].Description || old.Required != items[i].Required || old.Owner != items[i].Owner {
					modified++
				} else {
					retained++
				}
			} else {
				added++
			}
		}
		change := domain.ActionPlanChange{RootCauses: cmd.RootCauses, ActionOwner: cmd.ActionOwner, ActionDueAt: cmd.ActionDueAt, ActionItems: items, ChangeReason: cmd.ChangeReason, ExtensionReason: cmd.ExtensionReason}
		if err := round.ChangeActionPlan(change, now); err != nil {
			return nil, err
		}
		return map[string]string{"change_reason": strings.TrimSpace(cmd.ChangeReason), "extension_reason": strings.TrimSpace(cmd.ExtensionReason), "old_owner": oldOwner, "new_owner": round.Deviation.ActionOwner, "old_due_at": oldDue.Format(time.RFC3339), "new_due_at": round.Deviation.ActionDueAt.Format(time.RFC3339), "added": fmt.Sprintf("%d", added), "modified": fmt.Sprintf("%d", modified), "retained": fmt.Sprintf("%d", retained)}, nil
	})
}

func (s *Service) CompleteAction(roundID string, cmd CompleteActionCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "action_completed", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.CompleteActionBy(cmd.ActionItemID, cmd.EvidenceRef, cmd.Actor, now); err != nil {
			return nil, err
		}
		return map[string]string{"action_item_id": cmd.ActionItemID, "evidence_ref": strings.TrimSpace(cmd.EvidenceRef)}, nil
	})
}

func (s *Service) CorrectEvidence(roundID string, cmd CorrectEvidenceCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "evidence_corrected", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		old, err := round.CorrectEvidence(cmd.ActionItemID, cmd.EvidenceRef, cmd.Reason, cmd.Actor, now)
		if err != nil {
			return nil, err
		}
		return map[string]string{"action_item_id": cmd.ActionItemID, "old_evidence_ref": old, "new_evidence_ref": strings.TrimSpace(cmd.EvidenceRef), "reason": strings.TrimSpace(cmd.Reason)}, nil
	})
}

func (s *Service) RespondReviewIssue(roundID string, cmd RespondIssueCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "review_issue_responded", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.RespondReviewIssue(cmd.IssueID, cmd.Response, cmd.Actor, now); err != nil {
			return nil, err
		}
		return map[string]string{"issue_id": cmd.IssueID, "response": strings.TrimSpace(cmd.Response)}, nil
	})
}

func (s *Service) SubmitRetest(roundID string, cmd RetestCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "retest_submitted", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.SetRetest(cmd.MeasuredValue, cmd.Unit, cmd.MethodNote, cmd.Actor, now); err != nil {
			return nil, err
		}
		return map[string]string{"retest_value": fmt.Sprintf("%g", cmd.MeasuredValue), "assessment": string(domain.AssessmentPass), "retest_round": fmt.Sprintf("%d", len(round.Deviation.RetestRounds))}, nil
	})
}

func (s *Service) Review(roundID string, cmd ReviewCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "technical_reviewed", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		issues := make([]domain.ReviewIssue, len(cmd.Issues))
		for i, input := range cmd.Issues {
			issues[i] = domain.ReviewIssue{ID: s.newID("issue"), Category: strings.TrimSpace(input.Category), Description: strings.TrimSpace(input.Description), RequiresAction: input.RequiresAction}
		}
		if err := round.ReviewWithIssues(cmd.Decision, cmd.Note, cmd.Actor, issues, now); err != nil {
			return nil, err
		}
		return map[string]string{"decision": string(cmd.Decision), "review_note": strings.TrimSpace(cmd.Note), "issue_count": fmt.Sprintf("%d", len(issues)), "retest_round": fmt.Sprintf("%d", len(round.Deviation.RetestRounds))}, nil
	})
}

func draftSummary(round *domain.ProficiencyRound) map[string]string {
	return map[string]string{"title": round.Title, "analyte": round.Analyte, "target_value": fmt.Sprintf("%g", round.TargetValue), "tolerance": fmt.Sprintf("%g", round.Tolerance), "unit": round.Unit, "sample_code": round.SampleCode, "submission_deadline": round.SubmissionDeadline.Format(time.RFC3339)}
}

func changedFields(before, after map[string]string) map[string]string {
	result := map[string]string{}
	for key, old := range before {
		if after[key] != old {
			result[key+"_before"], result[key+"_after"] = old, after[key]
		}
	}
	return result
}

func (s *Service) Close(roundID string, cmd CloseCommand) (Result, error) {
	return s.change(roundID, cmd.CommandMeta, "round_closed", cmd, func(round *domain.ProficiencyRound, now time.Time) (map[string]string, error) {
		if err := round.SealArchive(cmd.Actor, now, round.Revision+1); err != nil {
			return nil, err
		}
		return map[string]string{"archive_digest": round.Archive.Digest, "closed_by": round.Archive.ClosedBy}, nil
	})
}

func (s *Service) change(roundID string, meta CommandMeta, operation string, command any, mutate func(*domain.ProficiencyRound, time.Time) (map[string]string, error)) (Result, error) {
	if strings.TrimSpace(roundID) == "" {
		return Result{}, domain.ErrNotFound
	}
	if strings.TrimSpace(meta.RequestID) == "" {
		return Result{}, domain.ErrRequestIDRequired
	}
	if strings.TrimSpace(meta.Actor) == "" {
		return Result{}, domain.NewValidationError("actor", "操作者不能为空")
	}
	now := s.now().UTC()
	round, replay, err := s.repo.Transact(roundID, meta.ExpectedRevision, strings.TrimSpace(meta.RequestID), operation,
		commandFingerprint(operation, command), strings.TrimSpace(meta.Actor), s.newID("evt"), nil, func(next *domain.ProficiencyRound) (map[string]string, error) {
			details, err := mutate(next, now)
			if err != nil {
				return nil, err
			}
			next.UpdatedAt = now
			return details, nil
		})
	if errors.Is(err, domain.ErrRevisionConflict) {
		latest, getErr := s.repo.Get(roundID)
		if getErr == nil {
			round = latest
		}
	}
	return Result{Round: round, Replay: replay}, err
}

func randomID(prefix string) string {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(bytes)
}

func stableRequestSuffix(requestID string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, requestID)
	clean = strings.Trim(clean, "-")
	if clean == "" {
		return randomID("request")
	}
	if len(clean) > 48 {
		digest := sha256.Sum256([]byte(requestID))
		clean = clean[:40] + "-" + hex.EncodeToString(digest[:])[:7]
	}
	return clean
}
