package eventsaliasing

import (
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

func TestEventsSnapshotDoesNotExposeMutableDetails(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := workflow.NewWithClock(repo, func() time.Time { return now })
	created, err := service.CreateRound(workflow.CreateRoundCommand{
		RequestID: "create", Actor: "负责人", Title: "能力验证", Analyte: "氨氮",
		TargetValue: 10, Tolerance: 1, Unit: "mg/L", SampleCode: "S-1", SubmissionDeadline: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	events, err := repo.Events(created.Round.ID)
	if err != nil {
		t.Fatal(err)
	}
	events[0].Details["title"] = "被外部篡改"
	again, err := repo.Events(created.Round.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].Details["title"] == "被外部篡改" {
		t.Fatalf("TestEventsSnapshotDoesNotExposeMutableDetails: mutating returned event changed repository state")
	}
}
