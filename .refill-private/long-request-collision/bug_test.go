package longrequestcollision

import (
	"strings"
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

func TestLongRequestIDsDoNotCollide(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := workflow.NewWithClock(repo, func() time.Time { return now })
	base := strings.Repeat("a", 48)
	makeCmd := func(requestID, title, sample string) workflow.CreateRoundCommand {
		return workflow.CreateRoundCommand{RequestID: requestID, Actor: "负责人", Title: title, Analyte: "氨氮", TargetValue: 10, Tolerance: 1, Unit: "mg/L", SampleCode: sample, SubmissionDeadline: now.Add(time.Hour)}
	}
	if _, err := service.CreateRound(makeCmd(base+"-one", "轮次一", "S-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateRound(makeCmd(base+"-two", "轮次二", "S-2")); err != nil {
		t.Fatalf("TestLongRequestIDsDoNotCollide: second distinct request unexpectedly failed: %v", err)
	}
}
