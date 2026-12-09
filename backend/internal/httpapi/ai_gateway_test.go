package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vniro/web-mvp/backend/internal/config"
)

func TestAIGatewayTransportBoundsAndSanitizes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCode   string
	}{
		{"provider outage", 503, `{"detail":"secret-key and private document text"}`, 503, "ai_unavailable"},
		{"unsupported document", 415, `{"detail":{"error":{"code":"unsupported_text_source","message":"private text"}}}`, 415, "unsupported_text_source"},
		{"invalid response", 200, `not JSON secret-key`, 502, "provider_invalid_response"},
		{"oversized response", 200, strings.Repeat("x", aiResponseLimit+1), 502, "provider_invalid_response"},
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
			if err == nil || status != tc.wantStatus || code != tc.wantCode {
				t.Fatalf("status=%d code=%s error=%v", status, code, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatal("provider body leaked into error")
			}
		})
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
	for _, path := range []string{"/api/v1/research-cards/1/attachments", "/api/v1/research-cards/1/attachments/2/process", "/api/v1/ai/retrieval", "/api/v1/ai/rag-search", "/api/v1/ai/conclusion-draft", "/api/v1/ai/nl-search"} {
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
	allowed := []aiSource{{ID: "chunk:7", Text: "verified source", ResearchCardID: 2, Provenance: json.RawMessage(`{"attachment_id":3}`)}}
	spoofed := map[string]any{"sources": []any{map[string]any{"id": "chunk:8", "text": "invented"}}}
	if constrainAISources(spoofed, allowed) == nil {
		t.Fatal("spoofed source accepted")
	}
	result := map[string]any{"sources": []any{map[string]any{"id": "chunk:7", "text": "tampered", "provenance": "forged"}}}
	if err := constrainAISources(result, allowed); err != nil {
		t.Fatal(err)
	}
	selected, ok := result["sources"].([]aiSource)
	if !ok || len(selected) == 0 {
		t.Fatal("missing selected sources")
	}
	if selected[0].Text != "verified source" || string(selected[0].Provenance) != `{"attachment_id":3}` {
		t.Fatal("provider source content escaped")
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

func testDocumentResult() map[string]any {
	sum := sha256.Sum256([]byte("Alice"))
	hash := hex.EncodeToString(sum[:])
	return map[string]any{"status": "succeeded", "pipeline_version": "document-ner-v1", "model": defaultNERModel, "ner_model": defaultNERModel, "embedding_model": defaultEmbeddingModel, "dimensions": float64(384), "sha256": hash, "content_hash": hash, "provenance": map[string]any{"research_card_id": float64(2), "attachment_id": float64(3), "sha256": hash}, "chunks": []any{map[string]any{"id": "part:0", "chunk_number": float64(0), "text": "Alice", "content_hash": hash, "char_start": float64(0), "char_end": float64(5), "embedding": testVector(), "entities": []any{map[string]any{"type": "PER", "value": "Alice", "normalized_value": "Alice", "chunk_id": "part:0", "start": float64(0), "end": float64(5), "sql": "ignored"}}, "provenance": map[string]any{"research_card_id": float64(2), "attachment_id": float64(3), "sha256": hash, "chunk_id": "part:0", "chunk_number": float64(0), "char_start": float64(0), "char_end": float64(5)}}}}
}

//nolint:forcetypeassert // These mutations operate on the fixed testDocumentResult fixture.
func TestAIDocumentRejectsForeignProvenanceAndMalformedChunks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"valid", func(map[string]any) {}},
		{"foreign card", func(result map[string]any) { result["provenance"].(map[string]any)["research_card_id"] = float64(9) }},
		{"foreign attachment", func(result map[string]any) {
			result["chunks"].([]any)[0].(map[string]any)["provenance"].(map[string]any)["attachment_id"] = float64(9)
		}},
		{"bad hash", func(result map[string]any) {
			result["chunks"].([]any)[0].(map[string]any)["content_hash"] = strings.Repeat("0", 64)
		}},
		{"bad chunk number", func(result map[string]any) { result["chunks"].([]any)[0].(map[string]any)["chunk_number"] = float64(2) }},
		{"bad vector", func(result map[string]any) { result["chunks"].([]any)[0].(map[string]any)["embedding"] = []any{1.0} }},
		{"foreign entity", func(result map[string]any) {
			result["chunks"].([]any)[0].(map[string]any)["entities"].([]any)[0].(map[string]any)["chunk_id"] = "foreign"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := testDocumentResult()
			hash := result["sha256"].(string)
			tc.mutate(result)
			chunks, err := (&server{}).validateDocumentResult(result, 2, 3, hash)
			if tc.name != "valid" {
				if err == nil {
					t.Fatal("malformed document accepted")
				}
				return
			}
			if err != nil || len(chunks) != 1 || chunks[0].text != "Alice" {
				t.Fatalf("chunks=%v err=%v", chunks, err)
			}
			entities, ok := result["entities"].([]map[string]any)
			if !ok || len(entities) == 0 {
				t.Fatal("missing entities")
			}
			entity := entities[0]
			if _, ok := entity["sql"]; ok {
				t.Fatal("unknown model entity field retained")
			}
		})
	}
}

func TestAIDocumentMultipartPreservesBytesAndMetadata(t *testing.T) {
	content := []byte("binary\x00attachment\r\n")
	body, contentType, err := documentMultipart("report.csv", "text/csv", content, 2, 3, "known-hash")
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(body, params["boundary"])
	fields := map[string]string{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		fields[part.FormName()] = string(data)
	}
	if fields["file"] != string(content) || fields["research_card_id"] != "2" || fields["attachment_id"] != "3" || fields["sha256"] != "known-hash" {
		t.Fatalf("multipart fields=%v", fields)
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

func TestAIDocumentPartialDoesNotAuthorizeReplacement(t *testing.T) {
	result := testDocumentResult()
	result["status"] = "partial"
	hash, ok := result["sha256"].(string)
	if !ok {
		t.Fatal("missing document hash")
	}
	if _, err := (&server{}).validateDocumentResult(result, 2, 3, hash); err == nil {
		t.Fatal("partial processing accepted for index replacement")
	}
}

func TestAIAttachmentRejectsOverflowedCardIDBeforeDatabaseAccess(t *testing.T) {
	request := httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/research-cards/4294967297/attachments/3/process", http.NoBody)
	route := chi.NewRouteContext()
	route.URLParams.Add("cardID", "4294967297")
	route.URLParams.Add("attachmentID", "3")
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, route))
	response := httptest.NewRecorder()
	(&server{}).aiProcessAttachment(response, request)
	if response.Code != 400 {
		t.Fatalf("status=%d", response.Code)
	}
}
