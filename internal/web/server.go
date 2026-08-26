package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/audit"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

const maxBodyBytes = 1 << 20

type Server struct {
	workflow *workflow.Service
	audit    *audit.Projector
	handler  http.Handler
}

type apiError struct {
	Error  string            `json:"error"`
	Code   string            `json:"code"`
	Fields map[string]string `json:"fields,omitempty"`
	Latest *audit.DetailView `json:"latest,omitempty"`
}

type mutationResponse struct {
	audit.DetailView
	IdempotentReplay bool `json:"idempotent_replay"`
}

func New(service *workflow.Service, projector *audit.Projector) *Server {
	server := &Server{workflow: service, audit: projector}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", server.HandleWorkspace)
	mux.HandleFunc("GET /assets/", server.HandleAssets)
	mux.HandleFunc("GET /api/health", server.HandleHealth)
	mux.HandleFunc("GET /api/rounds", server.HandleListRounds)
	mux.HandleFunc("POST /api/rounds", server.HandleCreateRound)
	mux.HandleFunc("GET /api/rounds/{id}", server.HandleGetRound)
	mux.HandleFunc("POST /api/rounds/{id}/draft", server.HandleReviseRound)
	mux.HandleFunc("GET /api/rounds/{id}/publish/preflight", server.HandlePublishPreflight)
	mux.HandleFunc("POST /api/rounds/{id}/publish", server.HandlePublishRound)
	mux.HandleFunc("POST /api/rounds/{id}/results", server.HandleSubmitResult)
	mux.HandleFunc("POST /api/rounds/{id}/results/correct", server.HandleCorrectResult)
	mux.HandleFunc("POST /api/rounds/{id}/deviation/confirm", server.HandleConfirmDeviation)
	mux.HandleFunc("POST /api/rounds/{id}/deviation/plan", server.HandleAnalysisPlan)
	mux.HandleFunc("POST /api/rounds/{id}/deviation/plan/change", server.HandleChangePlan)
	mux.HandleFunc("POST /api/rounds/{id}/actions/complete", server.HandleCompleteAction)
	mux.HandleFunc("POST /api/rounds/{id}/actions/evidence/correct", server.HandleCorrectEvidence)
	mux.HandleFunc("GET /api/rounds/{id}/actions/integrity", server.HandleEvidenceIntegrity)
	mux.HandleFunc("POST /api/rounds/{id}/retest", server.HandleRetest)
	mux.HandleFunc("POST /api/rounds/{id}/review", server.HandleReview)
	mux.HandleFunc("POST /api/rounds/{id}/review/issues/respond", server.HandleRespondIssue)
	mux.HandleFunc("POST /api/rounds/{id}/close", server.HandleClose)
	server.handler = recoverMiddleware(securityHeaders(mux))
	return server
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) HandleWorkspace(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	payload, err := assets.ReadFile("assets/index.html")
	if err != nil {
		http.Error(w, "工作台资源不可用", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (s *Server) HandleAssets(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(assets, "assets")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.StripPrefix("/assets/", http.FileServer(http.FS(sub))).ServeHTTP(w, r)
}

func (s *Server) HandleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) HandleListRounds(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := audit.RoundFilter{Keyword: query.Get("keyword"), Status: domain.RoundStatus(query.Get("status")), Role: query.Get("role")}
	fields := map[string]string{}
	if filter.Status != "" && !domain.ValidRoundStatus(filter.Status) {
		fields["status"] = "状态筛选值无效"
	}
	if filter.Role != "" && !domain.ValidTodoRole(filter.Role) {
		fields["role"] = "责任角色筛选值无效"
	}
	if text := query.Get("overdue"); text != "" {
		value, err := strconv.ParseBool(text)
		if err != nil {
			fields["overdue"] = "逾期筛选必须为 true 或 false"
		} else {
			filter.Overdue = value
		}
	}
	if len(fields) > 0 {
		writeError(w, &domain.ValidationError{Fields: fields})
		return
	}
	overview := s.audit.FilteredOverview(time.Now().UTC(), filter)
	writeJSON(w, http.StatusOK, map[string]any{"rounds": overview.Rounds, "overview": overview})
}

func (s *Server) HandleReviseRound(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.ReviseRoundCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.ReviseRound(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandlePublishPreflight(w http.ResponseWriter, r *http.Request) {
	view, err := s.workflow.PreflightPublish(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) HandleGetRound(w http.ResponseWriter, r *http.Request) {
	view, err := s.audit.Detail(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) HandleCreateRound(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CreateRoundCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.CreateRound(cmd)
	s.writeMutation(w, http.StatusCreated, result, err)
}

func (s *Server) HandlePublishRound(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CommandMeta
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.Publish(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleSubmitResult(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.SubmitResultCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.SubmitResult(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleCorrectResult(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CorrectResultCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.CorrectResult(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleConfirmDeviation(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.ConfirmDeviationCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.ConfirmDeviation(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleAnalysisPlan(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.AnalysisPlanCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.SubmitAnalysisPlan(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleChangePlan(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.ChangePlanCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.ChangeAnalysisPlan(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleCompleteAction(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CompleteActionCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.CompleteAction(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleCorrectEvidence(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CorrectEvidenceCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.CorrectEvidence(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleEvidenceIntegrity(w http.ResponseWriter, r *http.Request) {
	revision, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
	if err != nil {
		writeError(w, domain.NewValidationError("expected_revision", "expected_revision 必须为整数"))
		return
	}
	view, err := s.workflow.CheckEvidenceIntegrity(r.PathValue("id"), revision)
	if err != nil {
		if errors.Is(err, domain.ErrRevisionConflict) {
			s.writeConflict(w, r.PathValue("id"), err)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) HandleRetest(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.RetestCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.SubmitRetest(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleReview(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.ReviewCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.Review(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleRespondIssue(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.RespondIssueCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.RespondReviewIssue(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) HandleClose(w http.ResponseWriter, r *http.Request) {
	var cmd workflow.CloseCommand
	if !decodeJSON(w, r, &cmd) {
		return
	}
	result, err := s.workflow.Close(r.PathValue("id"), cmd)
	s.writeMutation(w, http.StatusOK, result, err)
}

func (s *Server) writeMutation(w http.ResponseWriter, status int, result workflow.Result, err error) {
	if err != nil {
		if errors.Is(err, domain.ErrRevisionConflict) {
			if result.Round != nil {
				s.writeConflict(w, result.Round.ID, err)
			} else {
				writeError(w, err)
			}
			return
		}
		writeError(w, err)
		return
	}
	view, err := s.audit.Detail(result.Round.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, mutationResponse{DetailView: view, IdempotentReplay: result.Replay})
}

func (s *Server) writeConflict(w http.ResponseWriter, roundID string, err error) {
	failure := apiError{Error: err.Error(), Code: "revision_conflict"}
	if roundID != "" {
		if latest, detailErr := s.audit.Detail(roundID); detailErr == nil {
			failure.Latest = &latest
		}
	}
	writeJSON(w, http.StatusConflict, failure)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if mediaType := r.Header.Get("Content-Type"); !strings.HasPrefix(mediaType, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, apiError{Error: "Content-Type 必须为 application/json", Code: "unsupported_media_type"})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "JSON 请求无效：" + friendlyDecodeError(err), Code: "invalid_json"})
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "请求只能包含一个 JSON 对象", Code: "invalid_json"})
		return false
	}
	return true
}

func friendlyDecodeError(err error) string {
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return fmt.Sprintf("第 %d 字节附近语法错误", syntax.Offset)
	}
	var typeError *json.UnmarshalTypeError
	if errors.As(err, &typeError) {
		return fmt.Sprintf("字段 %s 类型不正确", typeError.Field)
	}
	if errors.Is(err, io.EOF) {
		return "请求体不能为空"
	}
	return err.Error()
}

func writeError(w http.ResponseWriter, err error) {
	var validation *domain.ValidationError
	var mismatch *domain.IdempotencyMismatchError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeJSON(w, http.StatusNotFound, apiError{Error: err.Error(), Code: "not_found"})
	case errors.Is(err, domain.ErrRevisionConflict):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Code: "revision_conflict"})
	case errors.As(err, &mismatch):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Code: "request_id_conflict"})
	case errors.As(err, &validation):
		writeJSON(w, http.StatusUnprocessableEntity, apiError{Error: validation.Error(), Code: "validation_failed", Fields: validation.Fields})
	case errors.Is(err, domain.ErrRequestIDRequired), errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrClosed):
		writeJSON(w, http.StatusUnprocessableEntity, apiError{Error: err.Error(), Code: "business_rule_failed"})
	default:
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "服务内部错误", Code: "internal_error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				writeJSON(w, http.StatusInternalServerError, apiError{Error: "服务内部错误", Code: "internal_error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
