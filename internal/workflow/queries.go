package workflow

import (
	"errors"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type PublishPreflight struct {
	RoundID         string            `json:"round_id"`
	CurrentRevision int64             `json:"current_revision"`
	Baseline        domain.Baseline   `json:"pending_baseline"`
	Valid           bool              `json:"valid"`
	Fields          map[string]string `json:"fields"`
}

func (s *Service) PreflightPublish(roundID string) (PublishPreflight, error) {
	round, err := s.repo.Get(roundID)
	if err != nil {
		return PublishPreflight{}, err
	}
	if err := round.RequireStatus(domain.StatusDraft); err != nil {
		return PublishPreflight{}, err
	}
	now := s.now().UTC()
	view := PublishPreflight{RoundID: round.ID, CurrentRevision: round.Revision, Fields: map[string]string{}, Baseline: domain.Baseline{TargetValue: round.TargetValue, Tolerance: round.Tolerance, Unit: round.Unit, SampleCode: round.SampleCode, Deadline: round.SubmissionDeadline}}
	draft := domain.RoundDraft{Title: round.Title, Analyte: round.Analyte, TargetValue: round.TargetValue, Tolerance: round.Tolerance, Unit: round.Unit, SampleCode: round.SampleCode, SubmissionDeadline: round.SubmissionDeadline}
	if err := domain.ValidateRoundDraft(draft, now); err != nil {
		var validation *domain.ValidationError
		if errors.As(err, &validation) {
			for key, value := range validation.Fields {
				view.Fields[key] = value
			}
		} else {
			return PublishPreflight{}, err
		}
	}
	if !s.repo.ActiveSampleCodeAvailable(round.ID, round.SampleCode) {
		view.Fields["sample_code"] = "盲样编号已被其他活动轮次使用"
	}
	view.Valid = len(view.Fields) == 0
	return view, nil
}

type EvidenceIntegrityView struct {
	RoundID         string                 `json:"round_id"`
	CurrentRevision int64                  `json:"current_revision"`
	CanRetest       bool                   `json:"can_retest"`
	Issues          []domain.EvidenceIssue `json:"issues"`
}

func (s *Service) CheckEvidenceIntegrity(roundID string, expectedRevision int64) (EvidenceIntegrityView, error) {
	round, err := s.repo.Get(roundID)
	if err != nil {
		return EvidenceIntegrityView{}, err
	}
	if round.Revision != expectedRevision {
		return EvidenceIntegrityView{}, domain.ErrRevisionConflict
	}
	if err := round.RequireStatus(domain.StatusRemediation); err != nil {
		return EvidenceIntegrityView{}, err
	}
	if round.Deviation == nil {
		return EvidenceIntegrityView{}, domain.ErrInvalidTransition
	}
	issues := domain.EvidenceIntegrity(round.Deviation.ActionItems)
	canRetest := true
	for _, issue := range issues {
		if issue.Blocking {
			canRetest = false
		}
	}
	if len(round.Deviation.RetestRounds) > 0 {
		latest := round.Deviation.RetestRounds[len(round.Deviation.RetestRounds)-1]
		if latest.Decision == domain.ReviewRejected {
			for _, issue := range latest.Issues {
				if issue.Response == "" {
					canRetest = false
				}
			}
		}
	}
	return EvidenceIntegrityView{RoundID: round.ID, CurrentRevision: round.Revision, CanRetest: canRetest, Issues: issues}, nil
}
