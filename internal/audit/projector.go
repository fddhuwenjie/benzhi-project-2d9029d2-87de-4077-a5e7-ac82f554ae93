package audit

import (
	"fmt"
	"sort"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
)

type TimelineEntry struct {
	EventID     string             `json:"event_id"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Actor       string             `json:"actor"`
	RequestID   string             `json:"request_id"`
	FromStatus  domain.RoundStatus `json:"from_status"`
	ToStatus    domain.RoundStatus `json:"to_status"`
	Revision    int64              `json:"revision"`
	OccurredAt  time.Time          `json:"occurred_at"`
	Details     map[string]string  `json:"details,omitempty"`
}

type Todo struct {
	Role     string `json:"role"`
	Action   string `json:"action"`
	Priority string `json:"priority"`
}

type DetailView struct {
	Round    *domain.ProficiencyRound `json:"round"`
	Todos    []Todo                   `json:"todos"`
	Timeline []TimelineEntry          `json:"timeline"`
	Progress Progress                 `json:"progress"`
	Archive  ArchiveCheck             `json:"archive_check"`
	ReadOnly bool                     `json:"read_only"`
}

type Projector struct {
	repo *store.Repository
}

func New(repo *store.Repository) *Projector {
	return &Projector{repo: repo}
}

func (p *Projector) Detail(roundID string) (DetailView, error) {
	round, err := p.repo.Get(roundID)
	if err != nil {
		return DetailView{}, err
	}
	events, err := p.repo.Events(roundID)
	if err != nil {
		return DetailView{}, err
	}
	return DetailView{
		Round: round, Todos: Todos(round), Timeline: Timeline(events),
		Progress: BuildProgress(round), Archive: CheckArchive(round),
		ReadOnly: round.Status == domain.StatusClosed,
	}, nil
}

func Timeline(events []domain.AuditEvent) []TimelineEntry {
	entries := make([]TimelineEntry, 0, len(events))
	for _, event := range events {
		title, description := describe(event)
		entries = append(entries, TimelineEntry{
			EventID: event.EventID, Title: title, Description: description, Actor: event.Actor,
			RequestID: event.RequestID, FromStatus: event.FromStatus, ToStatus: event.ToStatus,
			Revision: event.Revision, OccurredAt: event.OccurredAt, Details: cloneDetails(event.Details),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].OccurredAt.Equal(entries[j].OccurredAt) {
			return entries[i].Revision < entries[j].Revision
		}
		return entries[i].OccurredAt.Before(entries[j].OccurredAt)
	})
	return entries
}

func Todos(round *domain.ProficiencyRound) []Todo {
	switch round.Status {
	case domain.StatusDraft:
		return []Todo{{Role: "质量负责人", Action: "核对盲样要求并发布轮次", Priority: "high"}}
	case domain.StatusPublished:
		return []Todo{{Role: "检测人员", Action: "在截止时间前提交盲样检测结果", Priority: deadlinePriority(round.SubmissionDeadline)}}
	case domain.StatusAwaitingConfirmation:
		return []Todo{{Role: "质量负责人", Action: "确认偏差等级或记录无偏差依据", Priority: "high"}}
	case domain.StatusRemediation:
		if round.Deviation != nil && len(round.Deviation.RetestRounds) > 0 {
			latest := round.Deviation.RetestRounds[len(round.Deviation.RetestRounds)-1]
			if latest.Decision == domain.ReviewRejected {
				for _, issue := range latest.Issues {
					if issue.Response == "" {
						return []Todo{{Role: "偏差处置执行人员", Action: "回应技术复核退回问题并补齐措施证据", Priority: "high"}}
					}
				}
			}
		}
		if round.Deviation == nil || round.Deviation.Status == domain.DeviationAnalyzing {
			return []Todo{{Role: "偏差处置执行人员", Action: "完成结构化根因分析和纠正措施计划", Priority: "high"}}
		}
		if !domain.AllRequiredEvidenceComplete(round.Deviation.ActionItems) {
			return []Todo{{Role: "偏差处置执行人员", Action: "执行纠正措施并登记必需证据", Priority: duePriority(round.Deviation.ActionDueAt)}}
		}
		return []Todo{{Role: "偏差处置执行人员", Action: "提交符合冻结基线的复测结果", Priority: "high"}}
	case domain.StatusAwaitingReview:
		if round.Deviation != nil && round.Deviation.ReviewDecision == domain.ReviewApproved {
			return []Todo{{Role: "质量负责人", Action: "关闭轮次并封存归档摘要", Priority: "normal"}}
		}
		return []Todo{{Role: "技术审核员", Action: "独立复核复测及措施证据", Priority: "high"}}
	case domain.StatusClosed:
		return []Todo{}
	default:
		return []Todo{{Role: "质量负责人", Action: "检查未知轮次状态", Priority: "high"}}
	}
}

func describe(event domain.AuditEvent) (string, string) {
	titles := map[string]string{
		"round_created": "建立轮次", "round_published": "发布并冻结基线",
		"result_submitted": "提交盲样结果", "deviation_confirmed": "确认偏差结论",
		"analysis_plan_submitted": "提交根因与措施计划", "action_completed": "登记措施证据",
		"retest_submitted": "提交复测结果", "technical_reviewed": "完成技术复核",
		"round_closed":        "关闭并封存归档",
		"round_draft_revised": "修订轮次草稿", "result_corrected": "更正检测结果",
		"analysis_plan_changed": "变更纠正措施计划", "evidence_corrected": "补正措施证据",
		"review_issue_responded": "回应复核退回问题",
	}
	title := titles[event.EventType]
	if title == "" {
		title = event.EventType
	}
	description := fmt.Sprintf("修订号 %d：%s → %s", event.Revision, event.FromStatus, event.ToStatus)
	return title, description
}

func deadlinePriority(deadline time.Time) string {
	if time.Until(deadline) < 24*time.Hour {
		return "high"
	}
	return "normal"
}

func duePriority(due time.Time) string {
	if due.IsZero() || time.Until(due) < 48*time.Hour {
		return "high"
	}
	return "normal"
}

func cloneDetails(details map[string]string) map[string]string {
	if details == nil {
		return nil
	}
	result := make(map[string]string, len(details))
	for key, value := range details {
		result[key] = value
	}
	return result
}
