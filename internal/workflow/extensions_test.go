package workflow

import (
	"errors"
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
)

func TestDraftRevisionPreflightAndActiveSampleUniqueness(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithClock(repo, func() time.Time { return now })
	first := createTestRound(t, service, "create-a", "SAMPLE-A", now)
	second := createTestRound(t, service, "create-b", "SAMPLE-B", now)
	revised, err := service.ReviseRound(first.Round.ID, ReviseRoundCommand{
		CommandMeta: CommandMeta{ExpectedRevision: first.Round.Revision, RequestID: "revise-a", Actor: "负责人"},
		Title:       "修订轮次", Analyte: "氨氮", TargetValue: 10, Tolerance: .25, Unit: "mg/L",
		SampleCode: "SAMPLE-A", SubmissionDeadline: now.Add(96 * time.Hour),
	})
	if err != nil || revised.Round.Revision != 2 || revised.Round.Tolerance != .25 {
		t.Fatalf("revise = %#v, err = %v", revised, err)
	}
	beforeEvents, _ := repo.Events(first.Round.ID)
	preflight, err := service.PreflightPublish(first.Round.ID)
	afterEvents, _ := repo.Events(first.Round.ID)
	if err != nil || !preflight.Valid || preflight.CurrentRevision != 2 || len(beforeEvents) != len(afterEvents) {
		t.Fatalf("preflight = %#v, err = %v", preflight, err)
	}
	_, err = service.ReviseRound(second.Round.ID, ReviseRoundCommand{
		CommandMeta: CommandMeta{ExpectedRevision: second.Round.Revision, RequestID: "duplicate", Actor: "负责人"},
		Title:       second.Round.Title, Analyte: second.Round.Analyte, TargetValue: 10, Tolerance: .5, Unit: "mg/L",
		SampleCode: "SAMPLE-A", SubmissionDeadline: now.Add(72 * time.Hour),
	})
	var validation *domain.ValidationError
	if !errors.As(err, &validation) || validation.Fields["sample_code"] == "" {
		t.Fatalf("duplicate err = %v", err)
	}
	unchanged, _ := repo.Get(second.Round.ID)
	if unchanged.Revision != second.Round.Revision || unchanged.SampleCode != "SAMPLE-B" {
		t.Fatalf("duplicate changed snapshot: %#v", unchanged)
	}
}

func TestCorrectionQuantificationAndRejectedRetestHistory(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithClock(repo, func() time.Time { return now })
	created := createTestRound(t, service, "flow-create", "FLOW-01", now)
	published, err := service.Publish(created.Round.ID, CommandMeta{ExpectedRevision: created.Round.Revision, RequestID: "flow-publish", Actor: "负责人"})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := service.SubmitResult(created.Round.ID, SubmitResultCommand{CommandMeta: CommandMeta{ExpectedRevision: published.Round.Revision, RequestID: "flow-result", Actor: "检测员"}, MeasuredValue: 11.6, Unit: "mg/L", MethodNote: "受控方法"})
	if err != nil {
		t.Fatal(err)
	}
	corrected, err := service.CorrectResult(created.Round.ID, CorrectResultCommand{SubmitResultCommand: SubmitResultCommand{CommandMeta: CommandMeta{ExpectedRevision: submitted.Round.Revision, RequestID: "flow-correct", Actor: "检测员"}, MeasuredValue: 11.5, Unit: "mg/L", MethodNote: "复核原始记录"}, CorrectionReason: "录入小数位错误"})
	if err != nil || len(corrected.Round.ResultVersions) != 2 || corrected.Round.Deviation.Metrics.ToleranceRatio != 3 {
		t.Fatalf("corrected = %#v, err = %v", corrected.Round, err)
	}
	confirmed, err := service.ConfirmDeviation(created.Round.ID, ConfirmDeviationCommand{CommandMeta: CommandMeta{ExpectedRevision: corrected.Round.Revision, RequestID: "flow-confirm", Actor: "负责人"}, Severity: "major", Note: "偏差达到三倍容差，存在仪器漂移风险"})
	if err != nil {
		t.Fatal(err)
	}
	planned, err := service.SubmitAnalysisPlan(created.Round.ID, AnalysisPlanCommand{CommandMeta: CommandMeta{ExpectedRevision: confirmed.Round.Revision, RequestID: "flow-plan", Actor: "执行人"}, RootCauses: domain.RootCauses{Equipment: "仪器漂移", Conclusion: "校准控制失效"}, ActionOwner: "执行人", ActionDueAt: now.Add(48 * time.Hour), ActionItems: []PlanActionInput{{Description: "重新校准仪器", Required: true}}})
	if err != nil {
		t.Fatal(err)
	}
	item := planned.Round.Deviation.ActionItems[0]
	completed, err := service.CompleteAction(created.Round.ID, CompleteActionCommand{CommandMeta: CommandMeta{ExpectedRevision: planned.Round.Revision, RequestID: "flow-complete", Actor: "执行人"}, ActionItemID: item.ID, EvidenceRef: "E-OLD"})
	if err != nil {
		t.Fatal(err)
	}
	correctedEvidence, err := service.CorrectEvidence(created.Round.ID, CorrectEvidenceCommand{CommandMeta: CommandMeta{ExpectedRevision: completed.Round.Revision, RequestID: "flow-evidence-correct", Actor: "执行人"}, ActionItemID: item.ID, EvidenceRef: "E-NEW", Reason: "原编号引用错误"})
	if err != nil || correctedEvidence.Round.Deviation.ActionItems[0].EvidenceHistory[0].PreviousRef != "E-OLD" {
		t.Fatalf("evidence correction err = %v", err)
	}
	integrity, err := service.CheckEvidenceIntegrity(created.Round.ID, correctedEvidence.Round.Revision)
	if err != nil || !integrity.CanRetest {
		t.Fatalf("integrity = %#v, err = %v", integrity, err)
	}
	firstRetest, err := service.SubmitRetest(created.Round.ID, RetestCommand{CommandMeta: CommandMeta{ExpectedRevision: correctedEvidence.Round.Revision, RequestID: "flow-retest-1", Actor: "复测员"}, MeasuredValue: 10.1, Unit: "mg/L", MethodNote: "校准后复测"})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := service.Review(created.Round.ID, ReviewCommand{CommandMeta: CommandMeta{ExpectedRevision: firstRetest.Round.Revision, RequestID: "flow-review-1", Actor: "审核员"}, Decision: domain.ReviewRejected, Note: "方法记录不完整", Issues: []ReviewIssueInput{{Category: "方法记录", Description: "缺少校准曲线复核记录", RequiresAction: true}}})
	if err != nil || rejected.Round.Status != domain.StatusRemediation {
		t.Fatalf("rejected = %#v, err = %v", rejected.Round, err)
	}
	issue := rejected.Round.Deviation.RetestRounds[0].Issues[0]
	responded, err := service.RespondReviewIssue(created.Round.ID, RespondIssueCommand{CommandMeta: CommandMeta{ExpectedRevision: rejected.Round.Revision, RequestID: "flow-response", Actor: "执行人"}, IssueID: issue.ID, Response: "已补齐复核记录并追加核验措施"})
	if err != nil {
		t.Fatal(err)
	}
	old := responded.Round.Deviation.ActionItems[0]
	changed, err := service.ChangeAnalysisPlan(created.Round.ID, ChangePlanCommand{CommandMeta: CommandMeta{ExpectedRevision: responded.Round.Revision, RequestID: "flow-plan-change", Actor: "执行人"}, RootCauses: responded.Round.Deviation.RootCauses, ActionOwner: "执行人", ActionDueAt: now.Add(48 * time.Hour), ChangeReason: "回应技术复核问题", ActionItems: []PlanActionInput{{ID: old.ID, Description: old.Description, Required: old.Required, Owner: old.Owner}, {Description: "补充校准曲线复核", Required: true, Owner: "执行人"}}})
	if err != nil {
		t.Fatal(err)
	}
	newItem := changed.Round.Deviation.ActionItems[1]
	completedAgain, err := service.CompleteAction(created.Round.ID, CompleteActionCommand{CommandMeta: CommandMeta{ExpectedRevision: changed.Round.Revision, RequestID: "flow-complete-2", Actor: "执行人"}, ActionItemID: newItem.ID, EvidenceRef: "E-SUPPLEMENT"})
	if err != nil {
		t.Fatal(err)
	}
	secondRetest, err := service.SubmitRetest(created.Round.ID, RetestCommand{CommandMeta: CommandMeta{ExpectedRevision: completedAgain.Round.Revision, RequestID: "flow-retest-2", Actor: "复测员"}, MeasuredValue: 10.0, Unit: "mg/L", MethodNote: "补充记录后再次复测"})
	if err != nil || len(secondRetest.Round.Deviation.RetestRounds) != 2 {
		t.Fatalf("second retest err = %v", err)
	}
	approved, err := service.Review(created.Round.ID, ReviewCommand{CommandMeta: CommandMeta{ExpectedRevision: secondRetest.Round.Revision, RequestID: "flow-review-2", Actor: "审核员"}, Decision: domain.ReviewApproved, Note: "证据完整，复测合格"})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := service.Close(created.Round.ID, CloseCommand{CommandMeta: CommandMeta{ExpectedRevision: approved.Round.Revision, RequestID: "flow-close", Actor: "负责人"}})
	if err != nil || closed.Round.Archive.RetestCount != 2 || closed.Round.Archive.FinalRetestRound != 2 {
		t.Fatalf("closed = %#v, err = %v", closed.Round.Archive, err)
	}
}

func createTestRound(t *testing.T, service *Service, requestID, sampleCode string, now time.Time) Result {
	t.Helper()
	result, err := service.CreateRound(CreateRoundCommand{RequestID: requestID, Actor: "负责人", Title: "能力验证", Analyte: "氨氮", TargetValue: 10, Tolerance: .5, Unit: "mg/L", SampleCode: sampleCode, SubmissionDeadline: now.Add(72 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
