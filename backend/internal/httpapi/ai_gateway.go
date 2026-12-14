package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/vniro/web-mvp/backend/internal/store"
)

const (
	aiResponseLimit       = 8 << 20
	defaultEmbeddingModel = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
	defaultNERModel       = "Davlan/xlm-roberta-base-ner-hrl"
)

type aiError struct {
	status int
	code   string
	stage  string
	reason string
}

type aiFailure struct {
	status int
	code   string
	stage  string
	reason string
}

func (e *aiError) Error() string { return e.code }
func classifiedAIError(status int, code, stage, reason string) error {
	return &aiError{status: status, code: code, stage: stage, reason: reason}
}
func invalidAI() error {
	return classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "invalid_payload")
}
func aiFailureFromError(err error) aiFailure {
	var failure *aiError
	if errors.As(err, &failure) {
		return aiFailure{status: failure.status, code: failure.code, stage: failure.stage, reason: failure.reason}
	}
	return aiFailure{status: http.StatusInternalServerError, code: "ai_persistence_error", stage: "persistence", reason: "database_error"}
}
func aiFailureDetails(err error) (status int, code string) {
	failure := aiFailureFromError(err)
	return failure.status, failure.code
}
func (s *server) embeddingModelName() string {
	if s.embeddingModel != "" {
		return s.embeddingModel
	}
	return defaultEmbeddingModel
}
func (s *server) nerModelName() string {
	if s.nerModel != "" {
		return s.nerModel
	}
	return defaultNERModel
}
func (s *server) llmModelName() string {
	if s.llmModel != "" {
		return s.llmModel
	}
	return "default"
}

// aiCall is the only outbound AI transport. No provider bodies or transport errors
// are exposed to clients or logs, and redirects never forward request bodies.
func (s *server) aiCall(r *http.Request, path, contentType string, body io.Reader) (map[string]any, error) {
	if strings.TrimSpace(s.aiURL) == "" {
		return nil, classifiedAIError(http.StatusServiceUnavailable, "ai_unavailable", "configuration", "provider_url_missing")
	}
	timeout := s.aiTimeout
	if timeout < time.Second || timeout > 120*time.Second {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.aiURL, "/")+path, body)
	if err != nil {
		return nil, classifiedAIError(http.StatusServiceUnavailable, "ai_unavailable", "configuration", "provider_url_invalid")
	}
	req.Header.Set("Content-Type", contentType)
	correlationID := correlationIDFromContext(ctx)
	req.Header.Set("X-Correlation-ID", correlationID)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		reason := "connection_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		} else if errors.Is(err, context.Canceled) {
			reason = "canceled"
		}
		return nil, classifiedAIError(http.StatusServiceUnavailable, "ai_unavailable", "transport", reason)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			s.logger.Warn("closing AI response body failed", "stage", "provider_response", "reason", "body_close_failed", "correlation_id", correlationID)
		}
	}()
	data, err := io.ReadAll(io.LimitReader(resp.Body, aiResponseLimit+1))
	if err != nil {
		return nil, classifiedAIError(http.StatusServiceUnavailable, "ai_unavailable", "provider_response", "read_failed")
	}
	if len(data) > aiResponseLimit {
		return nil, classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "provider_response", "response_too_large")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var envelope struct {
			Detail struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			} `json:"detail"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			envelope.Detail.Error.Code = ""
		}
		if envelope.Detail.Error.Code == "embedding_dimension_mismatch" {
			return nil, classifiedAIError(http.StatusBadGateway, "embedding_dimension_mismatch", "provider", "embedding_dimension_mismatch")
		}
		if resp.StatusCode >= 500 && resp.StatusCode != http.StatusBadGateway {
			return nil, classifiedAIError(http.StatusServiceUnavailable, "ai_unavailable", "provider", "server_error")
		}
		reason := "unexpected_status"
		switch {
		case resp.StatusCode == http.StatusBadGateway:
			reason = "bad_gateway"
		case resp.StatusCode == http.StatusTooManyRequests:
			reason = "rate_limited"
		case resp.StatusCode >= 400:
			reason = "client_error"
		}
		return nil, classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "provider", reason)
	}
	var result map[string]any
	if json.Unmarshal(data, &result) != nil || result == nil {
		return nil, classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "provider_response", "invalid_json")
	}
	return result, nil
}
func (s *server) aiJSON(r *http.Request, path string, input any) (map[string]any, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return nil, classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "request_serialization", "invalid_input")
	}
	return s.aiCall(r, path, "application/json", bytes.NewReader(body))
}
func validateAIResult(result map[string]any, version string) error {
	if result["pipeline_version"] != version {
		return invalidAI()
	}
	if result["status"] != "succeeded" && result["status"] != "partial" {
		return invalidAI()
	}
	model, ok := result["model"].(string)
	if !ok || strings.TrimSpace(model) == "" || len(model) > 150 {
		return invalidAI()
	}
	return nil
}
func vectorLiteral(value any) (string, error) {
	values, ok := value.([]any)
	if !ok || len(values) != 384 {
		return "", classifiedAIError(http.StatusBadGateway, "embedding_dimension_mismatch", "response_validation", "embedding_dimension_mismatch")
	}
	var b strings.Builder
	b.Grow(384 * 12)
	b.WriteByte('[')
	nonzero := false
	for i, item := range values {
		n, ok := item.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > math.MaxFloat32 {
			return "", classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "invalid_embedding_vector")
		}
		if n != 0 {
			nonzero = true
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(n, 'g', -1, 64))
	}
	if !nonzero {
		return "", classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "zero_embedding_vector")
	}
	b.WriteByte(']')
	return b.String(), nil
}

type aiRun struct {
	id                        int64
	operation, version, model string
}

func (s *server) beginAI(r *http.Request, operation, version, model string, metadata map[string]any) (aiRun, error) {
	run := aiRun{operation: operation, version: version, model: model}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return run, err
	}
	defer s.rollbackAI(ctx, tx)
	q := s.store.WithTx(tx)
	prompt, err := q.GetActiveAIPromptVersion(ctx, operation)
	if err != nil {
		return run, err
	}
	metadata["pipeline_version"], metadata["model"] = version, model
	metadata["embedding_model"], metadata["ner_model"], metadata["dimensions"] = s.embeddingModelName(), s.nerModelName(), 384
	metadata["correlation_id"] = correlationIDFromContext(ctx)
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return run, err
	}
	run.id, err = q.CreateAIRequest(ctx, store.CreateAIRequestParams{RequestedBy: int32Value(userFromContext(r).ID), OperationType: operation, ModelName: model, PromptVersionID: pgtype.Int8{Int64: prompt.ID, Valid: true}, InputMetadata: encoded})
	if err != nil {
		return run, err
	}
	if auditErr := s.aiAudit(ctx, q, r, run, "running", aiFailure{}); auditErr != nil {
		return run, auditErr
	}
	err = tx.Commit(ctx)
	return run, err
}
func (s *server) aiAuditMetadata(ctx context.Context, run aiRun, status string, failure aiFailure) map[string]any {
	metadata := map[string]any{
		"status": status, "operation_type": run.operation, "pipeline_version": run.version, "model": run.model,
		"embedding_model": s.embeddingModelName(), "ner_model": s.nerModelName(), "dimensions": 384,
		"correlation_id": correlationIDFromContext(ctx),
	}
	if failure.code != "" {
		metadata["failure_code"], metadata["stage"], metadata["reason"] = failure.code, failure.stage, failure.reason
	}
	return metadata
}
func (s *server) aiAudit(ctx context.Context, q *store.Queries, r *http.Request, run aiRun, status string, failure aiFailure) error {
	metadata, err := json.Marshal(s.aiAuditMetadata(ctx, run, status, failure))
	if err != nil {
		return err
	}
	return q.CreateAIAudit(ctx, store.CreateAIAuditParams{ActorUserID: int32Value(userFromContext(r).ID), AiRequestID: run.id, RequestCorrelationID: correlationIDFromContext(ctx), Metadata: metadata})
}
func (s *server) finishAITx(ctx context.Context, q *store.Queries, r *http.Request, run aiRun, result map[string]any, failure aiFailure) error {
	status, _ := result["status"].(string)
	if model, ok := result["model"].(string); ok {
		run.model = model
	}
	encoded, err := json.Marshal(persistedAIResult(run.operation, result))
	if err != nil {
		return err
	}
	sources := []byte("[]")
	if value, ok := result["sources"]; ok {
		sources, err = json.Marshal(value)
		if err != nil {
			return err
		}
	}
	params := store.CreateAIResultParams{AiRequestID: run.id, Status: status, ResultJson: encoded, ModelName: run.model, PipelineVersion: run.version, SourceReferences: sources}
	if failure.code != "" {
		params.ErrorCode = pgtype.Text{String: failure.code, Valid: true}
		params.ErrorMessage = pgtype.Text{String: "AI operation failed", Valid: true}
		err = q.FailAIRequest(ctx, store.FailAIRequestParams{ID: run.id, FailureCode: failure.code, FailureMessage: "AI operation failed"})
	} else {
		err = q.SucceedAIRequest(ctx, run.id)
	}
	if err != nil {
		return err
	}
	if err := q.CreateAIResult(ctx, params); err != nil {
		return err
	}
	return s.aiAudit(ctx, q, r, run, status, failure)
}
func (s *server) finishAI(r *http.Request, run aiRun, result map[string]any, mutate func(context.Context, pgx.Tx, *store.Queries) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer s.rollbackAI(ctx, tx)
	q := s.store.WithTx(tx)
	if mutate != nil {
		if err := mutate(ctx, tx, q); err != nil {
			return err
		}
	}
	if err := s.finishAITx(ctx, q, r, run, result, aiFailure{}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *server) rollbackAI(ctx context.Context, tx pgx.Tx) {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		s.logger.Warn("rolling back AI transaction", "error", err)
	}
}

func (s *server) failAI(w http.ResponseWriter, r *http.Request, run aiRun, cause error) {
	failure := aiFailureFromError(cause)
	status, code := failure.status, failure.code
	result := map[string]any{"request_id": run.id, "status": "failed", "pipeline_version": run.version, "model": run.model, "ner_model": s.nerModelName(), "embedding_model": s.embeddingModelName(), "dimensions": 384, "sources": []any{}, "code": code, "error": map[string]string{"code": code, "message": "AI-операция не выполнена"}}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err == nil {
		defer s.rollbackAI(ctx, tx)
		err = s.finishAITx(ctx, s.store.WithTx(tx), r, run, result, failure)
		if err == nil {
			err = tx.Commit(ctx)
		}
	}
	if err != nil {
		status = 500
		result["code"] = "ai_persistence_error"
		result["error"] = map[string]string{"code": "ai_persistence_error", "message": "Не удалось сохранить результат AI-операции"}
	}
	writeJSON(w, status, result)
}
func (s *server) completeAI(w http.ResponseWriter, r *http.Request, run aiRun, result map[string]any) {
	result["ner_model"], result["embedding_model"], result["dimensions"] = s.nerModelName(), s.embeddingModelName(), 384
	if err := s.finishAI(r, run, result, nil); err != nil {
		s.failAI(w, r, run, err)
		return
	}
	result["request_id"] = run.id
	writeJSON(w, 200, result)
}
