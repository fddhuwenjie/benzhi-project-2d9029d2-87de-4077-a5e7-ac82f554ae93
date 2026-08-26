package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/audit"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
	webui "benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/web"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

type selfCheckClient struct {
	baseURL string
	client  *http.Client
}

type selfCheckResponse struct {
	Round            *domain.ProficiencyRound `json:"round"`
	IdempotentReplay bool                     `json:"idempotent_replay"`
	ReadOnly         bool                     `json:"read_only"`
}

func runSelfCheck(address string) error {
	dataDir, err := os.MkdirTemp("", "benzhi-pt-selfcheck-*")
	if err != nil {
		return fmt.Errorf("创建自检数据目录: %w", err)
	}
	defer os.RemoveAll(dataDir)
	repo, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	service := workflow.New(repo)
	projector := audit.New(repo)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("自检监听 %s: %w", address, err)
	}
	server := &http.Server{
		Handler: webui.New(service, projector).Handler(), ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
	}
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve(listener) }()
	client := &selfCheckClient{
		baseURL: "http://" + listener.Addr().String(),
		client:  &http.Client{Timeout: 5 * time.Second},
	}
	checkErr := client.runFlow(dataDir)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	shutdownErr := server.Shutdown(shutdownCtx)
	cancel()
	serveErr := <-serveResult
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return fmt.Errorf("自检 HTTP 服务异常: %w", serveErr)
	}
	if checkErr != nil {
		return checkErr
	}
	if shutdownErr != nil {
		return fmt.Errorf("关闭自检服务: %w", shutdownErr)
	}
	fmt.Println("自检通过：真实 HTTP 退回复测闭环、组合筛选、幂等、冲突、页面和重启恢复均符合预期")
	return nil
}

func (c *selfCheckClient) runFlow(dataDir string) error {
	if err := c.expectPage(); err != nil {
		return err
	}
	deadline := time.Now().UTC().Add(48 * time.Hour)
	created, status, err := c.post("/api/rounds", map[string]any{
		"request_id": "self-create", "actor": "质量负责人甲", "title": "自检能力验证轮次",
		"analyte": "水质氨氮", "target_value": 10.0, "tolerance": 0.5, "unit": "mg/L",
		"sample_code": "SELF-PT-001", "submission_deadline": deadline,
	})
	if err != nil || status != http.StatusCreated {
		return stepError("建立轮次", status, err)
	}
	roundID := created.Round.ID
	published, status, err := c.postRound(roundID, "publish", meta(created.Round.Revision, "self-publish", "质量负责人甲"))
	if err != nil || status != http.StatusOK {
		return stepError("发布轮次", status, err)
	}
	resultPayload := map[string]any{
		"expected_revision": published.Round.Revision, "request_id": "self-result", "actor": "检测人员乙",
		"measured_value": 11.2, "unit": "mg/L", "method_note": "分光光度法，双平行测定",
	}
	submitted, status, err := c.postRound(roundID, "results", resultPayload)
	if err != nil || status != http.StatusOK || submitted.Round.Submission.Assessment != domain.AssessmentDeviation {
		return stepError("提交超差结果", status, err)
	}
	replayed, status, err := c.postRound(roundID, "results", resultPayload)
	if err != nil || status != http.StatusOK || !replayed.IdempotentReplay || replayed.Round.Revision != submitted.Round.Revision {
		return stepError("验证结果幂等重放", status, err)
	}
	_, conflictStatus, _ := c.postRound(roundID, "deviation/confirm", map[string]any{
		"expected_revision": published.Round.Revision, "request_id": "self-stale", "actor": "质量负责人甲",
		"severity": "major", "confirmation_note": "故意使用过期修订号",
	})
	if conflictStatus != http.StatusConflict {
		return fmt.Errorf("验证修订冲突: 期望 HTTP 409，实际 %d", conflictStatus)
	}
	confirmed, status, err := c.postRound(roundID, "deviation/confirm", map[string]any{
		"expected_revision": submitted.Round.Revision, "request_id": "self-confirm", "actor": "质量负责人甲",
		"severity": "major", "confirmation_note": "结果超过冻结允许偏差，确认为重大偏差",
	})
	if err != nil || status != http.StatusOK {
		return stepError("确认偏差", status, err)
	}
	planned, status, err := c.postRound(roundID, "deviation/plan", map[string]any{
		"expected_revision": confirmed.Round.Revision, "request_id": "self-plan", "actor": "执行人员丙",
		"root_causes":  map[string]any{"personnel": "标准液配制后未执行交叉核对", "equipment": "", "method": "校准曲线复核不足", "environment": "", "conclusion": "标准液配制和曲线复核控制失效"},
		"action_owner": "执行人员丙", "action_due_at": time.Now().UTC().Add(24 * time.Hour),
		"action_items": []map[string]any{{"description": "重新配制标准液并完成双人核验", "required": true}},
	})
	if err != nil || status != http.StatusOK || len(planned.Round.Deviation.ActionItems) != 1 {
		return stepError("提交根因与措施计划", status, err)
	}
	actionID := planned.Round.Deviation.ActionItems[0].ID
	completed, status, err := c.postRound(roundID, "actions/complete", map[string]any{
		"expected_revision": planned.Round.Revision, "request_id": "self-evidence", "actor": "执行人员丙",
		"action_item_id": actionID, "evidence_ref": "QA-EVIDENCE-2026-001",
	})
	if err != nil || status != http.StatusOK {
		return stepError("登记措施证据", status, err)
	}
	retested, status, err := c.postRound(roundID, "retest", map[string]any{
		"expected_revision": completed.Round.Revision, "request_id": "self-retest", "actor": "检测人员丁",
		"measured_value": 10.1, "unit": "mg/L", "method_note": "更换标准液后按受控方法复测",
	})
	if err != nil || status != http.StatusOK {
		return stepError("提交复测", status, err)
	}
	rejected, status, err := c.postRound(roundID, "review", map[string]any{
		"expected_revision": retested.Round.Revision, "request_id": "self-review", "actor": "技术审核员戊",
		"decision": "rejected", "review_note": "方法记录需要补充",
		"issues": []map[string]any{{"category": "方法记录", "description": "缺少校准曲线复核记录", "requires_action": false}},
	})
	if err != nil || status != http.StatusOK || rejected.Round.Status != domain.StatusRemediation {
		return stepError("技术复核退回", status, err)
	}
	issueID := rejected.Round.Deviation.RetestRounds[0].Issues[0].ID
	responded, status, err := c.postRound(roundID, "review/issues/respond", map[string]any{
		"expected_revision": rejected.Round.Revision, "request_id": "self-response", "actor": "执行人员丙",
		"issue_id": issueID, "response": "已补齐校准曲线复核记录",
	})
	if err != nil || status != http.StatusOK {
		return stepError("回应复核问题", status, err)
	}
	retestedAgain, status, err := c.postRound(roundID, "retest", map[string]any{
		"expected_revision": responded.Round.Revision, "request_id": "self-retest-2", "actor": "检测人员丁",
		"measured_value": 10.0, "unit": "mg/L", "method_note": "补齐方法记录后再次复测",
	})
	if err != nil || status != http.StatusOK || len(retestedAgain.Round.Deviation.RetestRounds) != 2 {
		return stepError("再次复测", status, err)
	}
	reviewed, status, err := c.postRound(roundID, "review", map[string]any{
		"expected_revision": retestedAgain.Round.Revision, "request_id": "self-review-2", "actor": "技术审核员戊",
		"decision": "approved", "review_note": "第二次复测合格且退回问题已回应",
	})
	if err != nil || status != http.StatusOK {
		return stepError("再次技术复核", status, err)
	}
	closed, status, err := c.postRound(roundID, "close", meta(reviewed.Round.Revision, "self-close", "质量负责人甲"))
	if err != nil || status != http.StatusOK || closed.Round.Status != domain.StatusClosed || closed.Round.Archive == nil {
		return stepError("关闭归档", status, err)
	}
	if closed.Round.Archive.RetestCount != 2 || closed.Round.Archive.FinalRetestRound != 2 {
		return errors.New("归档摘要未包含两次复测历史")
	}
	if status, count, err := c.list("?keyword=SELF-PT&status=closed"); err != nil || status != http.StatusOK || count != 1 {
		return stepError("组合筛选", status, err)
	}
	if status, _, _ := c.list("?status=unknown"); status != http.StatusUnprocessableEntity {
		return fmt.Errorf("非法筛选期望 HTTP 422，实际 %d", status)
	}
	if status, count, err := c.list("?overdue=true"); err != nil || status != http.StatusOK || count != 0 {
		return stepError("关闭轮次排除逾期", status, err)
	}
	digest := closed.Round.Archive.Digest
	recoveredRepo, err := store.Open(dataDir)
	if err != nil {
		return fmt.Errorf("重新打开存储: %w", err)
	}
	recoveredView, err := audit.New(recoveredRepo).Detail(roundID)
	if err != nil {
		return fmt.Errorf("读取恢复详情: %w", err)
	}
	if !recoveredView.ReadOnly || recoveredView.Round.Archive == nil || recoveredView.Round.Archive.Digest != digest {
		return errors.New("重启恢复后的归档摘要或只读状态不一致")
	}
	return nil
}

func (c *selfCheckClient) list(query string) (int, int, error) {
	response, err := c.client.Get(c.baseURL + "/api/rounds" + query)
	if err != nil {
		return 0, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, 0, nil
	}
	var body struct {
		Rounds []json.RawMessage `json:"rounds"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&body); err != nil {
		return response.StatusCode, 0, err
	}
	return response.StatusCode, len(body.Rounds), nil
}

func (c *selfCheckClient) expectPage() error {
	response, err := c.client.Get(c.baseURL + "/")
	if err != nil {
		return fmt.Errorf("访问工作台页面: %w", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 256*1024))
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK || !bytes.Contains(payload, []byte("能力验证偏差闭环工作台")) {
		return fmt.Errorf("工作台页面检查失败: HTTP %d", response.StatusCode)
	}
	return nil
}

func (c *selfCheckClient) postRound(roundID, action string, payload any) (selfCheckResponse, int, error) {
	return c.post("/api/rounds/"+roundID+"/"+action, payload)
}

func (c *selfCheckClient) post(path string, payload any) (selfCheckResponse, int, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return selfCheckResponse{}, 0, err
	}
	request, err := http.NewRequest(http.MethodPost, c.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return selfCheckResponse{}, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return selfCheckResponse{}, 0, err
	}
	defer response.Body.Close()
	var result selfCheckResponse
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil {
			return result, response.StatusCode, err
		}
		return result, response.StatusCode, nil
	}
	var failure struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&failure)
	return result, response.StatusCode, fmt.Errorf("%s: %s", failure.Code, failure.Error)
}

func meta(revision int64, requestID, actor string) map[string]any {
	return map[string]any{"expected_revision": revision, "request_id": requestID, "actor": actor}
}

func stepError(step string, status int, err error) error {
	if err == nil {
		err = errors.New("响应内容不符合预期")
	}
	return fmt.Errorf("自检步骤“%s”失败（HTTP %d）: %w", step, status, err)
}
