package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vniro/web-mvp/backend/internal/config"
)

func TestAIGatewayTransportBoundsAndSanitizes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCode   string
		wantStage  string
		wantReason string
	}{
		{"provider outage", 503, `{"detail":"secret-key and private document text"}`, 503, "ai_unavailable", "provider", "server_error"},
		{"invalid response", 200, `not JSON secret-key`, 502, "provider_invalid_response", "provider_response", "invalid_json"},
		{"oversized response", 200, strings.Repeat("x", aiResponseLimit+1), 502, "provider_invalid_response", "provider_response", "response_too_large"},
		{"provider rate limit", 429, `{"detail":"private quota information"}`, 502, "provider_invalid_response", "provider", "rate_limited"},
		{"known provider error", 502, `{"detail":{"error":{"code":"embedding_dimension_mismatch","message":"secret"}}}`, 502, "embedding_dimension_mismatch", "provider", "embedding_dimension_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Errorf("write upstream response: %v", err)
				}
			}))
			defer upstream.Close()
			s := &server{aiURL: upstream.URL}
			_, err := s.aiJSON(httptest.NewRequestWithContext(t.Context(), "POST", "/", http.NoBody), "/v1/embeddings", map[string]string{"text": "hello"})
			status, code := aiFailureDetails(err)
			failure := aiFailureFromError(err)
			if err == nil || status != tc.wantStatus || code != tc.wantCode || failure.stage != tc.wantStage || failure.reason != tc.wantReason {
				t.Fatalf("status=%d code=%s stage=%s reason=%s error=%v", status, code, failure.stage, failure.reason, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "quota") {
				t.Fatal("provider details leaked into error")
			}
		})
	}
}

func TestAIAuditMetadataCorrelatesClassifiedFailure(t *testing.T) {
	ctx := context.WithValue(t.Context(), correlationContextKey, "unit-ai-audit")
	s := &server{}
	failure := aiFailure{status: http.StatusServiceUnavailable, code: "ai_unavailable", stage: "provider", reason: "server_error"}
	metadata := s.aiAuditMetadata(ctx, aiRun{operation: "embedding", version: "v1", model: "test-model"}, "failed", failure)
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"correlation_id": "unit-ai-audit", "status": "failed", "failure_code": "ai_unavailable",
		"stage": "provider", "reason": "server_error",
	} {
		if got[key] != want {
			t.Errorf("%s=%v, want %q", key, got[key], want)
		}
	}
}

func TestAIGatewayCorrelationCancellationAndRedirect(t *testing.T) {
	called := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		if r.Header.Get("X-Correlation-ID") != "unit-ai" {
			t.Error("missing correlation ID")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "succeeded"})
	}))
	defer upstream.Close()
	s := &server{aiURL: upstream.URL}
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/", http.NoBody)
	r = r.WithContext(context.WithValue(r.Context(), correlationContextKey, "unit-ai"))
	if _, err := s.aiJSON(r, "/ok", map[string]string{"text": "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.aiJSON(r, "/redirect", map[string]string{"text": "private"}); err == nil {
		t.Fatal("redirect accepted")
	}
	if called != 2 {
		t.Fatalf("redirect forwarded request: calls=%d", called)
	}
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	if _, err := s.aiJSON(r.WithContext(ctx), "/ok", nil); err == nil {
		t.Fatal("canceled request accepted")
	}
}

func TestAIProtectedRoutesRequireAuthentication(t *testing.T) {
	handler := NewHandler(nil, config.Config{}, nil)
	for _, path := range []string{"/api/v1/research-cards/duplicate-check", "/api/v1/ai/conclusion-draft", "/api/v1/ai/nl-search", "/api/v1/research-cards/1/index", "/api/v1/ai/retrieve", "/api/v1/ai/rag-search"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), "POST", path, http.NoBody))
		if response.Code != 401 {
			t.Fatalf("%s: status=%d", path, response.Code)
		}
	}
}

func testVector() []any {
	vector := make([]any, 384)
	for i := range vector {
		vector[i] = float64(i+1) / 384
	}
	return vector
}
func TestAIVectorRejectsInvalidCoordinates(t *testing.T) {
	if _, err := vectorLiteral(testVector()); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{[]any{1.0}, append([]any{math.NaN()}, testVector()[1:]...), append([]any{math.Inf(1)}, testVector()[1:]...), append([]any{math.MaxFloat64}, testVector()[1:]...), append([]any{"1"}, testVector()[1:]...)} {
		if _, err := vectorLiteral(value); err == nil {
			t.Fatal("invalid vector accepted")
		}
	}
	zero := make([]any, 384)
	for i := range zero {
		zero[i] = float64(0)
	}
	if _, err := vectorLiteral(zero); err == nil {
		t.Fatal("zero cosine vector accepted")
	}
}

func TestAIRAGSourcesAreDatabaseOwned(t *testing.T) {
	allowed := []aiSource{
		{ID: "chunk:7", Text: "verified card source", ResearchCardID: 2, Provenance: json.RawMessage(`{"research_card_id":2}`)},
		{ID: "chunk:8", Text: "verified document source", ResearchCardID: 2, GeneratedDocumentID: 4, Provenance: json.RawMessage(`{"generated_document_id":4}`)},
	}
	spoofed := map[string]any{"sources": []any{map[string]any{"id": "chunk:10", "text": "invented"}}}
	if constrainAISources(spoofed, allowed) == nil {
		t.Fatal("spoofed source accepted")
	}
	result := map[string]any{"sources": []any{
		map[string]any{"id": "chunk:7", "text": "tampered", "provenance": "forged"},
		map[string]any{"id": "chunk:8", "generated_document_id": float64(99)},
	}}
	if err := constrainAISources(result, allowed); err != nil {
		t.Fatal(err)
	}
	selected, ok := result["sources"].([]aiSource)
	if !ok || len(selected) != 2 {
		t.Fatal("missing selected sources")
	}
	if selected[0].Text != "verified card source" || selected[1].GeneratedDocumentID != 4 ||
		string(selected[1].Provenance) != `{"generated_document_id":4}` {
		t.Fatalf("provider source content escaped: %#v", selected)
	}
}

func TestAIWhitelistRejectsSQLAndInvalidFilters(t *testing.T) {
	for _, filters := range []map[string]any{{"sql": "SELECT * FROM users"}, {"department_id": "4"}, {"status": "deleted"}, {"date_from": "2026-02-30"}, {"date_from": "2026-12-01", "date_to": "2026-01-01"}, {"q": 3.0}} {
		if _, err := validatedAIFilters(filters); err == nil {
			t.Fatalf("accepted filters: %v", filters)
		}
	}
	if err := validateNLFields(map[string]any{"filters": map[string]any{}, "sql": "SELECT 1"}); err == nil {
		t.Fatal("top-level model SQL accepted")
	}
	filters, err := validatedAIFilters(map[string]any{"status": "approved", "date_from": "2026-01-01", "q": "fish"})
	if err != nil || filters["status"] != "approved" || filters["q"] != "fish" {
		t.Fatalf("valid filters rejected: %v %v", filters, err)
	}
}

func TestAINLResultRedactsQueryWithoutChangingResponse(t *testing.T) {
	filters := map[string]string{"q": "private fallback query", "status": "approved"}
	result := map[string]any{"status": "succeeded", "filters": filters}
	persisted := persistedAIResult("natural_language_search", result)
	encoded, err := json.Marshal(persisted)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private fallback query") {
		t.Fatal("query archived in AI result")
	}
	persistedFilters, ok := persisted["filters"].(map[string]string)
	if !ok || persistedFilters["status"] != "approved" || filters["q"] != "private fallback query" {
		t.Fatal("redaction corrupted filters or interactive response")
	}
	metadata, ok := persisted["filter_metadata"].(map[string]any)
	if !ok {
		t.Fatal("missing filter metadata")
	}
	fingerprint, ok := metadata["q_sha256"].(string)
	if !ok || len(fingerprint) != 64 {
		t.Fatal("missing query fingerprint")
	}
}
