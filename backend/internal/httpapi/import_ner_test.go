package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testImportNERHash = "8a4c10ff837dd8b2046ca38c0e8a4a89e746b537379e237d220a864cd98a52ef"

func importNERPayload(fileName, hash string) map[string]any {
	return map[string]any{
		"status":           "succeeded",
		"pipeline_version": importNERPipelineVersion,
		"model":            "test-ner",
		"ner_model":        "test-ner",
		"file_name":        fileName,
		"mime_type":        importNERMIMEType,
		"sha256":           hash,
		"import_file_id":   float64(73),
		"entities": []any{
			map[string]any{"type": "LOC", "value": "Москва", "normalized_value": "москва", "start": float64(8), "end": float64(14)},
		},
		"warnings": []any{},
		"provenance": map[string]any{
			"import_file_id": float64(73),
			"sha256":         hash,
			"file_name":      fileName,
			"mime_type":      importNERMIMEType,
			"chunk_count":    float64(1),
			"entity_count":   float64(1),
		},
	}
}

func TestExtractImportEntitiesSendsBoundedMultipartRequest(t *testing.T) {
	const fileName = "survey.docx"
	content := []byte("docx bytes")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/import-entities" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data;") {
			t.Errorf("content type=%q", r.Header.Get("Content-Type"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart body: %v", err)
			return
		}
		if got := r.FormValue("import_file_id"); got != "73" {
			t.Errorf("import_file_id=%q", got)
		}
		if got := r.FormValue("sha256"); got != testImportNERHash {
			t.Errorf("sha256=%q", got)
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("read file part: %v", err)
			return
		}
		defer func() {
			if closeErr := file.Close(); closeErr != nil {
				t.Errorf("close file part: %v", closeErr)
			}
		}()
		if header.Filename != fileName {
			t.Errorf("filename=%q", header.Filename)
		}
		if got := header.Header.Get("Content-Type"); got != importNERMIMEType {
			t.Errorf("file content type=%q", got)
		}
		got, err := io.ReadAll(file)
		if err != nil {
			t.Errorf("read uploaded file: %v", err)
		} else if !bytes.Equal(got, content) {
			t.Errorf("uploaded content=%q", got)
		}
		writeJSON(w, http.StatusOK, importNERPayload(fileName, testImportNERHash))
	}))
	defer upstream.Close()

	s := &server{aiURL: upstream.URL}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	result, err := s.extractImportEntities(request, 73, fileName, content, testImportNERHash)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" || result.PipelineVersion != importNERPipelineVersion || result.ImportFileID != 73 {
		t.Fatalf("unexpected result metadata: %+v", result)
	}
	if len(result.Entities) != 1 || result.Entities[0].Type != "LOC" || result.Entities[0].Start != 8 || result.Entities[0].End != 14 {
		t.Fatalf("unexpected entities: %+v", result.Entities)
	}
}

func TestExtractImportEntitiesRejectsInvalidResponse(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{
			name: "hash mismatch",
			mutate: func(response map[string]any) {
				response["sha256"] = strings.Repeat("0", 64)
			},
		},
		{
			name: "invalid status",
			mutate: func(response map[string]any) {
				response["status"] = "failed"
			},
		},
		{
			name: "invalid pipeline version",
			mutate: func(response map[string]any) {
				response["pipeline_version"] = "document-ner-v1"
			},
		},
		{
			name: "invalid offsets",
			mutate: func(response map[string]any) {
				response["entities"] = []any{map[string]any{"type": "LOC", "value": "x", "normalized_value": "x", "start": float64(4), "end": float64(4)}}
			},
		},
		{
			name: "entity limit",
			mutate: func(response map[string]any) {
				entities := make([]any, 2049)
				for i := range entities {
					entities[i] = map[string]any{"type": "LOC", "value": "x", "normalized_value": "x", "start": float64(i), "end": float64(i + 1)}
				}
				response["entities"] = entities
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := importNERPayload("survey.docx", testImportNERHash)
			tc.mutate(response)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if err := json.NewEncoder(w).Encode(response); err != nil {
					t.Errorf("encode response: %v", err)
				}
			}))
			defer upstream.Close()

			s := &server{aiURL: upstream.URL}
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
			_, err := s.extractImportEntities(request, 73, "survey.docx", []byte("docx bytes"), testImportNERHash)
			status, code := aiFailureDetails(err)
			if err == nil || status != http.StatusBadGateway || code != "provider_invalid_response" {
				t.Fatalf("status=%d code=%s error=%v", status, code, err)
			}
		})
	}
}

func TestExtractImportEntitiesRejectsOversizeUpload(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("oversized content reached the AI service")
	}))
	defer upstream.Close()

	s := &server{aiURL: upstream.URL}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	content := make([]byte, int(maxFileSize+1))
	_, err := s.extractImportEntities(request, 73, "survey.docx", content, testImportNERHash)
	status, code := aiFailureDetails(err)
	if err == nil || status != http.StatusBadGateway || code != "provider_invalid_response" {
		t.Fatalf("status=%d code=%s error=%v", status, code, err)
	}
}
