package audit

import (
	"sort"
	"strings"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type RoundListItem struct {
	ID                string             `json:"id"`
	Title             string             `json:"title"`
	Analyte           string             `json:"analyte"`
	SampleCode        string             `json:"sample_code"`
	Status            domain.RoundStatus `json:"status"`
	Revision          int64              `json:"revision"`
	Deadline          time.Time          `json:"submission_deadline"`
	UpdatedAt         time.Time          `json:"updated_at"`
	NextRole          string             `json:"next_role,omitempty"`
	NextAction        string             `json:"next_action,omitempty"`
	NeedsAttention    bool               `json:"needs_attention"`
	OverdueSubmission bool               `json:"overdue_submission"`
	OverdueAction     bool               `json:"overdue_action"`
}

type Overview struct {
	Total              int                        `json:"total"`
	Active             int                        `json:"active"`
	Closed             int                        `json:"closed"`
	NeedsAttention     int                        `json:"needs_attention"`
	OverdueSubmissions int                        `json:"overdue_submissions"`
	OverdueActions     int                        `json:"overdue_actions"`
	ByStatus           map[domain.RoundStatus]int `json:"by_status"`
	Rounds             []RoundListItem            `json:"rounds"`
}

type RoundFilter struct {
	Keyword string
	Status  domain.RoundStatus
	Role    string
	Overdue bool
}

func (p *Projector) Overview(now time.Time) Overview {
	return p.FilteredOverview(now, RoundFilter{})
}

func (p *Projector) FilteredOverview(now time.Time, filter RoundFilter) Overview {
	rounds := p.repo.List()
	view := Overview{ByStatus: map[domain.RoundStatus]int{}, Rounds: make([]RoundListItem, 0, len(rounds))}
	for _, round := range rounds {
		item := RoundListItem{
			ID: round.ID, Title: round.Title, Analyte: round.Analyte, SampleCode: round.SampleCode,
			Status: round.Status, Revision: round.Revision, Deadline: round.SubmissionDeadline,
			UpdatedAt: round.UpdatedAt,
		}
		todos := Todos(round)
		if len(todos) > 0 {
			item.NextRole = todos[0].Role
			item.NextAction = todos[0].Action
			item.NeedsAttention = todos[0].Priority == "high"
		}
		if round.Status == domain.StatusPublished && now.After(round.SubmissionDeadline) {
			item.NeedsAttention = true
			item.OverdueSubmission = true
		}
		if round.Status == domain.StatusRemediation && round.Deviation != nil && !round.Deviation.ActionDueAt.IsZero() && now.After(round.Deviation.ActionDueAt) {
			item.NeedsAttention = true
			item.OverdueAction = true
		}
		keyword := strings.ToLower(strings.TrimSpace(filter.Keyword))
		if keyword != "" && !strings.Contains(strings.ToLower(round.Title), keyword) && !strings.Contains(strings.ToLower(round.Analyte), keyword) && !strings.Contains(strings.ToLower(round.SampleCode), keyword) {
			continue
		}
		if filter.Status != "" && round.Status != filter.Status {
			continue
		}
		if filter.Role != "" && item.NextRole != filter.Role {
			continue
		}
		if filter.Overdue && !item.OverdueSubmission && !item.OverdueAction {
			continue
		}
		view.Total++
		view.ByStatus[round.Status]++
		if round.Status == domain.StatusClosed {
			view.Closed++
		} else {
			view.Active++
		}
		if item.OverdueSubmission {
			view.OverdueSubmissions++
		}
		if item.OverdueAction {
			view.OverdueActions++
		}
		if item.NeedsAttention {
			view.NeedsAttention++
		}
		view.Rounds = append(view.Rounds, item)
	}
	sort.SliceStable(view.Rounds, func(i, j int) bool {
		if view.Rounds[i].NeedsAttention != view.Rounds[j].NeedsAttention {
			return view.Rounds[i].NeedsAttention
		}
		if view.Rounds[i].UpdatedAt.Equal(view.Rounds[j].UpdatedAt) {
			return view.Rounds[i].ID < view.Rounds[j].ID
		}
		return view.Rounds[i].UpdatedAt.After(view.Rounds[j].UpdatedAt)
	})
	return view
}
