package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/audit"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

func TestWorkspaceAndAPIErrorMapping(t *testing.T) {
	repo, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(workflow.New(repo), audit.New(repo)).Handler()
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "能力验证偏差闭环工作台") {
		t.Fatalf("page status = %d", page.Code)
	}

	invalid := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/rounds", strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(invalid, request)
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid status = %d, body = %s", invalid.Code, invalid.Body.String())
	}

	payload, _ := json.Marshal(workflow.CreateRoundCommand{
		RequestID: "web-create", Actor: "负责人", Title: "轮次", Analyte: "氨氮",
		TargetValue: 10, Tolerance: .5, Unit: "mg/L", SampleCode: "PT-01",
		SubmissionDeadline: time.Now().UTC().Add(time.Hour),
	})
	created := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/rounds", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(created, request)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), "web-create") {
		t.Fatalf("create status = %d, body = %s", created.Code, created.Body.String())
	}
}
