package store

import (
	"fmt"
	"sort"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type RoundIntegrity struct {
	RoundID      string `json:"round_id"`
	Revision     int64  `json:"revision"`
	EventCount   int    `json:"event_count"`
	RequestCount int    `json:"request_count"`
	Valid        bool   `json:"valid"`
}

type IntegrityReport struct {
	RoundCount   int              `json:"round_count"`
	EventCount   int              `json:"event_count"`
	RequestCount int              `json:"request_count"`
	Rounds       []RoundIntegrity `json:"rounds"`
}

func (r *Repository) CheckIntegrity() (IntegrityReport, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.checkIntegrityLocked()
}

func (r *Repository) checkIntegrityLocked() (IntegrityReport, error) {
	report := IntegrityReport{RoundCount: len(r.rounds), RequestCount: len(r.idempotency)}
	ids := make([]string, 0, len(r.rounds))
	for id := range r.rounds {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		round := r.rounds[id]
		events := r.events[id]
		entry := RoundIntegrity{RoundID: id, Revision: round.Revision, EventCount: len(events), Valid: true}
		for index, event := range events {
			expected := int64(index + 1)
			if event.RoundID != id || event.Revision != expected {
				return IntegrityReport{}, fmt.Errorf("轮次 %s 第 %d 个事件修订无效", id, index+1)
			}
			if index > 0 && event.FromStatus != events[index-1].ToStatus {
				return IntegrityReport{}, fmt.Errorf("轮次 %s 第 %d 个事件状态迁移不连续", id, index+1)
			}
			if event.RequestID == "" || event.EventID == "" {
				return IntegrityReport{}, fmt.Errorf("轮次 %s 第 %d 个事件缺少追溯标识", id, index+1)
			}
		}
		if round.Revision != int64(len(events)) {
			return IntegrityReport{}, fmt.Errorf("轮次 %s 快照修订 %d 与事件数 %d 不一致", id, round.Revision, len(events))
		}
		if len(events) > 0 && round.Status != events[len(events)-1].ToStatus {
			return IntegrityReport{}, fmt.Errorf("轮次 %s 快照状态与最终事件不一致", id)
		}
		for _, record := range r.idempotency {
			if record.RoundID == id {
				entry.RequestCount++
			}
		}
		report.EventCount += len(events)
		report.Rounds = append(report.Rounds, entry)
	}
	for key, record := range r.idempotency {
		round, ok := r.rounds[record.RoundID]
		if !ok {
			return IntegrityReport{}, fmt.Errorf("幂等记录 %q 指向不存在的轮次", key)
		}
		if record.Revision < 1 || record.Revision > round.Revision {
			return IntegrityReport{}, fmt.Errorf("幂等记录 %q 的修订号无效", key)
		}
		if record.Snapshot.ID != record.RoundID || record.Snapshot.Revision != record.Revision {
			return IntegrityReport{}, fmt.Errorf("幂等记录 %q 的响应快照无效", key)
		}
		status, ok := statusAtRevision(r.events[record.RoundID], record.Revision)
		if !ok || status != record.Snapshot.Status {
			return IntegrityReport{}, fmt.Errorf("幂等记录 %q 的响应状态与事件不一致", key)
		}
	}
	return report, nil
}

func statusAtRevision(events []domain.AuditEvent, revision int64) (domain.RoundStatus, bool) {
	if revision < 1 || revision > int64(len(events)) {
		return "", false
	}
	return events[revision-1].ToStatus, true
}
