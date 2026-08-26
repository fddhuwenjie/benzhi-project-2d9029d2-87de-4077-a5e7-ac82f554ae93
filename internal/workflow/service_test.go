package workflow

import (
	"errors"
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
)

func TestWorkflowHappyPathAndReplay(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithClock(repo, func() time.Time { return now })
	created, err := service.CreateRound(CreateRoundCommand{
		RequestID: "create", Actor: "负责人", Title: "能力验证", Analyte: "氨氮",
		TargetValue: 10, Tolerance: .5, Unit: "mg/L", SampleCode: "PT-01",
		SubmissionDeadline: now.Add(72 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	published, err := service.Publish(created.Round.ID, CommandMeta{ExpectedRevision: 1, RequestID: "publish", Actor: "负责人"})
	if err != nil {
		t.Fatal(err)
	}
	resultCommand := SubmitResultCommand{CommandMeta: CommandMeta{ExpectedRevision: 2, RequestID: "result", Actor: "检测员"}, MeasuredValue: 11, Unit: "mg/L", MethodNote: "受控方法"}
	submitted, err := service.SubmitResult(created.Round.ID, resultCommand)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.SubmitResult(created.Round.ID, resultCommand)
	if err != nil || !replay.Replay || replay.Round.Revision != submitted.Round.Revision {
		t.Fatalf("replay = %#v, err = %v", replay, err)
	}
	_, err = service.ConfirmDeviation(created.Round.ID, ConfirmDeviationCommand{CommandMeta: CommandMeta{ExpectedRevision: published.Round.Revision, RequestID: "stale", Actor: "负责人"}, Severity: "major", Note: "确认超差"})
	if !errors.Is(err, domain.ErrRevisionConflict) {
		t.Fatalf("stale err = %v", err)
	}
}
