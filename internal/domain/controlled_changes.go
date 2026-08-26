package domain

import (
	"fmt"
	"strings"
	"time"
)

type ActionPlanChange struct {
	RootCauses      RootCauses
	ActionOwner     string
	ActionDueAt     time.Time
	ActionItems     []ActionItem
	ChangeReason    string
	ExtensionReason string
}

func (r *ProficiencyRound) ChangeActionPlan(change ActionPlanChange, now time.Time) error {
	if err := r.RequireStatus(StatusRemediation); err != nil {
		return err
	}
	if r.Deviation == nil || r.Deviation.Status != DeviationExecuting {
		return ErrInvalidTransition
	}
	afterRejectedReview := false
	if len(r.Deviation.RetestRounds) > 0 {
		latest := r.Deviation.RetestRounds[len(r.Deviation.RetestRounds)-1]
		afterRejectedReview = latest.Decision == ReviewRejected
		if !afterRejectedReview {
			return ErrInvalidTransition
		}
	}
	fields := map[string]string{}
	if strings.TrimSpace(change.ChangeReason) == "" {
		AddValidation(fields, "change_reason", "计划变更原因不能为空")
	}
	if strings.TrimSpace(change.RootCauses.Conclusion) == "" {
		AddValidation(fields, "root_causes.conclusion", "根因结论不能为空")
	}
	if strings.TrimSpace(change.RootCauses.Personnel) == "" && strings.TrimSpace(change.RootCauses.Equipment) == "" && strings.TrimSpace(change.RootCauses.Method) == "" && strings.TrimSpace(change.RootCauses.Environment) == "" {
		AddValidation(fields, "root_causes", "人员、设备、方法、环境因素至少填写一项")
	}
	if strings.TrimSpace(change.ActionOwner) == "" {
		AddValidation(fields, "action_owner", "措施负责人不能为空")
	}
	if change.ActionDueAt.IsZero() || !change.ActionDueAt.After(now) {
		AddValidation(fields, "action_due_at", "措施期限必须晚于当前时间")
	}
	if change.ActionDueAt.After(r.Deviation.ActionDueAt) && strings.TrimSpace(change.ExtensionReason) == "" {
		AddValidation(fields, "extension_reason", "延后措施期限必须填写延期原因")
	}
	if len(change.ActionItems) == 0 {
		AddValidation(fields, "action_items", "至少需要一项纠正措施")
	}
	oldItems := map[string]ActionItem{}
	for _, item := range r.Deviation.ActionItems {
		oldItems[item.ID] = item
	}
	seen := map[string]bool{}
	for i, item := range change.ActionItems {
		if strings.TrimSpace(item.Description) == "" {
			AddValidation(fields, fmt.Sprintf("action_items.%d.description", i), "措施内容不能为空")
		}
		if item.ID == "" || seen[item.ID] {
			AddValidation(fields, fmt.Sprintf("action_items.%d.id", i), "措施标识不能为空且不可重复")
		}
		seen[item.ID] = true
		if old, ok := oldItems[item.ID]; ok && (old.Completed || afterRejectedReview) {
			if item.Description != old.Description || item.Required != old.Required || item.EvidenceRef != old.EvidenceRef || item.Completed != old.Completed || item.CompletedAt != old.CompletedAt || item.CompletedBy != old.CompletedBy || item.Owner != old.Owner {
				AddValidation(fields, fmt.Sprintf("action_items.%d", i), "已完成且带证据的措施不可删除或改写")
			}
		}
	}
	for id, old := range oldItems {
		if (old.Completed || afterRejectedReview) && !seen[id] {
			AddValidation(fields, "action_items", "已完成且带证据的措施不可删除")
		}
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	r.Deviation.RootCauses = change.RootCauses
	r.Deviation.ActionOwner = strings.TrimSpace(change.ActionOwner)
	r.Deviation.ActionDueAt = change.ActionDueAt.UTC()
	r.Deviation.ActionItems = change.ActionItems
	r.Deviation.PlanVersion++
	r.rebuildEvidenceRefs()
	return nil
}

func ValidRoundStatus(value RoundStatus) bool {
	switch value {
	case StatusDraft, StatusPublished, StatusAwaitingConfirmation, StatusRemediation, StatusAwaitingReview, StatusClosed:
		return true
	default:
		return false
	}
}

func ValidTodoRole(value string) bool {
	switch value {
	case "质量负责人", "检测人员", "偏差处置执行人员", "技术审核员":
		return true
	default:
		return false
	}
}
