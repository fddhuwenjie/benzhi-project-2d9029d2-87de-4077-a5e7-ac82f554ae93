package domain

import (
	"errors"
	"testing"
	"time"
)

func TestDeviationClosureRules(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	round := testPublishedRound(t, now)
	deviation, assessment := Assess(11.2, *round.Baseline)
	if assessment != AssessmentDeviation {
		t.Fatalf("assessment = %s", assessment)
	}
	err := round.SetResult(ResultSubmission{ID: "result-1", RoundID: round.ID, MeasuredValue: 11.2, Unit: "mg/L", MethodNote: "方法", SubmittedBy: "检测员", SubmittedAt: now, DeviationValue: deviation, Assessment: assessment})
	if err != nil {
		t.Fatal(err)
	}
	if err := round.ConfirmDeviation("major", "结果超出冻结基线", "质量负责人", now); err != nil {
		t.Fatal(err)
	}
	items := []ActionItem{{ID: "action-1", Description: "重新配制标准液", Required: true}}
	causes := RootCauses{Method: "标准液核验不足", Conclusion: "标准液控制失效"}
	if err := round.SetAnalysisAndPlan(causes, "执行人", now.Add(time.Hour), items, now); err != nil {
		t.Fatal(err)
	}
	if err := round.SetRetest(10.1, "mg/L", "复测方法", "检测员", now); err == nil {
		t.Fatal("缺少证据时复测应失败")
	}
	if err := round.CompleteAction("action-1", "E-001", now); err != nil {
		t.Fatal(err)
	}
	if err := round.SetRetest(10.8, "mg/L", "复测方法", "检测员", now); err == nil {
		t.Fatal("复测仍超差时应失败")
	}
	if err := round.SetRetest(10.1, "mg/L", "复测方法", "检测员", now); err != nil {
		t.Fatal(err)
	}
	if err := round.Review(ReviewApproved, "证据充分", "执行人", now); err == nil {
		t.Fatal("措施负责人不应复核自己的措施")
	}
	if err := round.Review(ReviewApproved, "证据充分", "审核员", now); err != nil {
		t.Fatal(err)
	}
	if err := round.SealArchive("质量负责人", now, 9); err != nil {
		t.Fatal(err)
	}
	digest := round.Archive.Digest
	if digest == "" || round.Status != StatusClosed {
		t.Fatal("归档未封存")
	}
	if err := round.CompleteAction("action-1", "E-002", now); !errors.Is(err, ErrClosed) {
		t.Fatalf("关闭后变更错误 = %v", err)
	}
	if round.Archive.Digest != digest {
		t.Fatal("关闭后归档指纹发生变化")
	}
}

func TestNoDeviationRequiresBasis(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	round := testPublishedRound(t, now)
	deviation, assessment := Assess(11, *round.Baseline)
	if err := round.SetResult(ResultSubmission{ID: "result", RoundID: round.ID, MeasuredValue: 11, Unit: "mg/L", MethodNote: "方法", SubmittedBy: "检测员", SubmittedAt: now, DeviationValue: deviation, Assessment: assessment}); err != nil {
		t.Fatal(err)
	}
	if err := round.ConfirmDeviation("none", "依据短", "负责人", now); err == nil {
		t.Fatal("超差结果的无偏差结论缺少充分依据时应失败")
	}
	if err := round.ConfirmDeviation("none", "经标准物质证书确认目标值录入有误，判定无偏差", "负责人", now); err != nil {
		t.Fatal(err)
	}
	if round.Status != StatusAwaitingReview || round.Deviation.Status != DeviationDismissed {
		t.Fatalf("status = %s, deviation = %s", round.Status, round.Deviation.Status)
	}
}

func testPublishedRound(t *testing.T, now time.Time) *ProficiencyRound {
	t.Helper()
	round := &ProficiencyRound{
		ID: "round-1", Title: "测试轮次", Analyte: "氨氮", TargetValue: 10,
		Tolerance: .5, Unit: "mg/L", SampleCode: "PT-001",
		SubmissionDeadline: now.Add(24 * time.Hour), Status: StatusDraft, CreatedAt: now,
	}
	if err := round.Freeze(now); err != nil {
		t.Fatal(err)
	}
	return round
}
