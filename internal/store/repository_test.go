package store

import (
	"errors"
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

func TestRepositoryRecoveryConflictAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	seed := &domain.ProficiencyRound{ID: "round-1", Title: "轮次", Status: domain.StatusDraft, CreatedAt: now, UpdatedAt: now}
	created, replay, err := repo.Transact(seed.ID, 0, "request-1", "round_created", "fingerprint-1", "甲", "event-1", seed, func(next *domain.ProficiencyRound) (map[string]string, error) {
		next.UpdatedAt = now
		return map[string]string{"title": next.Title}, nil
	})
	if err != nil || replay || created.Revision != 1 {
		t.Fatalf("create = %#v, replay = %v, err = %v", created, replay, err)
	}
	replayed, replay, err := repo.Transact(seed.ID, 99, "request-1", "round_created", "fingerprint-1", "甲", "ignored", nil, func(*domain.ProficiencyRound) (map[string]string, error) {
		t.Fatal("幂等重放不应再次调用变更函数")
		return nil, nil
	})
	if err != nil || !replay || replayed.Revision != 1 {
		t.Fatalf("replay revision = %d, replay = %v, err = %v", replayed.Revision, replay, err)
	}
	_, _, err = repo.Transact(seed.ID, 0, "request-2", "round_published", "fingerprint-2", "甲", "event-2", nil, func(*domain.ProficiencyRound) (map[string]string, error) { return nil, nil })
	if !errors.Is(err, domain.ErrRevisionConflict) {
		t.Fatalf("conflict err = %v", err)
	}
	recovered, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	round, err := recovered.Get(seed.ID)
	if err != nil || round.Revision != 1 {
		t.Fatalf("recovered = %#v, err = %v", round, err)
	}
	events, err := recovered.Events(seed.ID)
	if err != nil || len(events) != 1 || events[0].RequestID != "request-1" {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
}
