package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

type eventRecord struct {
	Event       domain.AuditEvent       `json:"event"`
	Operation   string                  `json:"operation"`
	Fingerprint string                  `json:"fingerprint"`
	Snapshot    domain.ProficiencyRound `json:"snapshot"`
}

type idempotencyRecord struct {
	RoundID     string                  `json:"round_id"`
	RequestID   string                  `json:"request_id"`
	Operation   string                  `json:"operation"`
	Fingerprint string                  `json:"fingerprint"`
	Revision    int64                   `json:"revision"`
	Snapshot    domain.ProficiencyRound `json:"snapshot"`
}

type Mutation func(round *domain.ProficiencyRound) (details map[string]string, err error)

type Repository struct {
	mu          sync.RWMutex
	dir         string
	rounds      map[string]*domain.ProficiencyRound
	events      map[string][]domain.AuditEvent
	idempotency map[string]idempotencyRecord
}

func Open(dir string) (*Repository, error) {
	repo := &Repository{
		dir: dir, rounds: map[string]*domain.ProficiencyRound{},
		events: map[string][]domain.AuditEvent{}, idempotency: map[string]idempotencyRecord{},
	}
	if err := repo.prepare(); err != nil {
		return nil, err
	}
	if err := repo.recover(); err != nil {
		return nil, err
	}
	return repo, nil
}

func (r *Repository) Get(id string) (*domain.ProficiencyRound, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	round, ok := r.rounds[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneRound(round), nil
}

func (r *Repository) List() []*domain.ProficiencyRound {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*domain.ProficiencyRound, 0, len(r.rounds))
	for _, round := range r.rounds {
		result = append(result, cloneRound(round))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

func (r *Repository) Events(roundID string) ([]domain.AuditEvent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.rounds[roundID]; !ok {
		return nil, domain.ErrNotFound
	}
	stored := r.events[roundID]
	result := make([]domain.AuditEvent, len(stored))
	for i, event := range stored {
		event.Details = cloneDetails(event.Details)
		result[i] = event
	}
	return result, nil
}

func (r *Repository) ActiveSampleCodeAvailable(roundID, sampleCode string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for id, round := range r.rounds {
		if id != roundID && round.Status != domain.StatusClosed && strings.EqualFold(strings.TrimSpace(round.SampleCode), strings.TrimSpace(sampleCode)) {
			return false
		}
	}
	return true
}

func (r *Repository) Transact(
	roundID string,
	expectedRevision int64,
	requestID string,
	operation string,
	fingerprint string,
	actor string,
	eventID string,
	seed *domain.ProficiencyRound,
	mutate Mutation,
) (*domain.ProficiencyRound, bool, error) {
	if requestID == "" {
		return nil, false, domain.ErrRequestIDRequired
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	key := idempotencyKey(roundID, requestID)
	if previous, ok := r.idempotency[key]; ok {
		if previous.Operation != operation || previous.Fingerprint != fingerprint {
			return nil, false, &domain.IdempotencyMismatchError{RequestID: requestID}
		}
		return cloneRound(&previous.Snapshot), true, nil
	}

	current, exists := r.rounds[roundID]
	if !exists {
		if seed == nil || expectedRevision != 0 {
			return nil, false, domain.ErrNotFound
		}
		current = cloneRound(seed)
		current.Revision = 0
	} else if seed != nil {
		return nil, false, &domain.ValidationError{Fields: map[string]string{"id": "轮次标识已存在"}}
	}
	if current.Revision != expectedRevision {
		return nil, false, domain.ErrRevisionConflict
	}

	next := cloneRound(current)
	from := next.Status
	details, err := mutate(next)
	if err != nil {
		return nil, false, err
	}
	if next.Status != domain.StatusClosed {
		for id, other := range r.rounds {
			if id != roundID && other.Status != domain.StatusClosed && strings.EqualFold(strings.TrimSpace(other.SampleCode), strings.TrimSpace(next.SampleCode)) {
				return nil, false, domain.NewValidationError("sample_code", "盲样编号已被其他活动轮次使用")
			}
		}
	}
	next.Revision = current.Revision + 1
	event := domain.AuditEvent{
		EventID: eventID, RoundID: roundID, EventType: operation, Actor: actor,
		RequestID: requestID, FromStatus: from, ToStatus: next.Status,
		Revision: next.Revision, OccurredAt: next.UpdatedAt, Details: details,
	}
	if event.OccurredAt.IsZero() {
		return nil, false, errors.New("内部错误：变更未设置更新时间")
	}
	record := eventRecord{Event: event, Operation: operation, Fingerprint: fingerprint, Snapshot: *next}
	if err := r.appendEvent(record); err != nil {
		return nil, false, fmt.Errorf("追加审计事件: %w", err)
	}
	if err := r.writeSnapshot(next); err != nil {
		return nil, false, fmt.Errorf("写入聚合快照: %w", err)
	}
	idem := idempotencyRecord{
		RoundID: roundID, RequestID: requestID, Operation: operation,
		Fingerprint: fingerprint,
		Revision:    next.Revision, Snapshot: *next,
	}
	if err := r.writeIdempotency(idem); err != nil {
		return nil, false, fmt.Errorf("写入幂等记录: %w", err)
	}
	r.rounds[roundID] = next
	r.events[roundID] = append(r.events[roundID], event)
	r.idempotency[key] = idem
	return cloneRound(next), false, nil
}

func cloneRound(round *domain.ProficiencyRound) *domain.ProficiencyRound {
	if round == nil {
		return nil
	}
	payload, _ := json.Marshal(round)
	var result domain.ProficiencyRound
	_ = json.Unmarshal(payload, &result)
	return &result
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

func idempotencyKey(roundID, requestID string) string {
	return roundID + "\x00" + requestID
}
