package audit

import (
	"fmt"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type Milestone struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Completed bool   `json:"completed"`
	Current   bool   `json:"current"`
}

type Progress struct {
	CompletedSteps int         `json:"completed_steps"`
	TotalSteps     int         `json:"total_steps"`
	Percent        int         `json:"percent"`
	Milestones     []Milestone `json:"milestones"`
}

type ArchiveCheck struct {
	Available bool   `json:"available"`
	Valid     bool   `json:"valid"`
	Digest    string `json:"digest,omitempty"`
	Message   string `json:"message"`
}

func BuildProgress(round *domain.ProficiencyRound) Progress {
	keys := []struct {
		key   string
		label string
	}{
		{"baseline", "发布基线"},
		{"result", "提交结果"},
		{"confirmation", "确认偏差"},
		{"remediation", "完成措施"},
		{"review", "独立复核"},
		{"archive", "关闭归档"},
	}
	completed := progressCount(round)
	progress := Progress{CompletedSteps: completed, TotalSteps: len(keys), Percent: completed * 100 / len(keys)}
	progress.Milestones = make([]Milestone, 0, len(keys))
	for index, definition := range keys {
		progress.Milestones = append(progress.Milestones, Milestone{
			Key: definition.key, Label: definition.label,
			Completed: index < completed, Current: index == completed && completed < len(keys),
		})
	}
	return progress
}

func CheckArchive(round *domain.ProficiencyRound) ArchiveCheck {
	if round == nil || round.Status != domain.StatusClosed {
		return ArchiveCheck{Available: false, Valid: false, Message: "轮次尚未形成归档摘要"}
	}
	check := ArchiveCheck{Available: round.Archive != nil}
	if round.Archive != nil {
		check.Digest = round.Archive.Digest
	}
	if err := domain.VerifyArchive(round); err != nil {
		check.Message = fmt.Sprintf("归档校验失败：%v", err)
		return check
	}
	check.Valid = true
	check.Message = "归档摘要指纹有效，内容与最终修订一致"
	return check
}

func progressCount(round *domain.ProficiencyRound) int {
	if round == nil {
		return 0
	}
	count := 0
	if round.Baseline != nil {
		count = 1
	}
	if round.Submission != nil {
		count = 2
	}
	if round.Deviation != nil && round.Deviation.Severity != "" {
		count = 3
	}
	if round.Deviation != nil {
		if round.Deviation.Severity == "none" || domain.AllRequiredEvidenceComplete(round.Deviation.ActionItems) && round.Deviation.RetestValue != nil {
			count = 4
		}
		if round.Deviation.ReviewDecision == domain.ReviewApproved {
			count = 5
		}
	}
	if round.Status == domain.StatusClosed && round.Archive != nil {
		count = 6
	}
	return count
}
