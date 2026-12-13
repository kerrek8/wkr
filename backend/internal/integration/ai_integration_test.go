package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/httpapi"
)

const (
	integrationNERModel       = "Davlan/xlm-roberta-base-ner-hrl"
	integrationEmbeddingModel = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
	integrationDOCXType       = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

// This suite exercises the real gateway and PostgreSQL while replacing only the
// internal AI HTTP boundary. Extraction/model correctness belongs to AI tests.
func TestAIHTTPScenariosAgainstPostgreSQL(t *testing.T) {
	h := newIntegrationHarness(t)
	t.Setenv("NER_MODEL", integrationNERModel)
	t.Setenv("EMBEDDING_MODEL", integrationEmbeddingModel)
	t.Setenv("EMBEDDING_DIMENSIONS", "384")
	t.Setenv("LLM_MODEL", "integration-llm")
	fake := &integrationAI{t: t}
	aiServer := httptest.NewServer(fake)
	t.Cleanup(aiServer.Close)
	cfg := config.Load()
	cfg.AIURL = aiServer.URL
	cfg.SecureCookie = false
	cfg.SessionTTL = 2 * time.Hour
	server := httptest.NewServer(httpapi.NewHandler(h.pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(server.Close)

	owner := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	manager := loginAIClient(t, server.URL, "manager", "Manager123!")
	admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := h.pool.Exec(ctx, `
INSERT INTO users (department_id,role_id,full_name,login,password_hash)
SELECT department_id,role_id,'Peer integration researcher','ai-peer',password_hash FROM users WHERE login='researcher';
WITH department AS (
    INSERT INTO departments (organization_id,name)
    SELECT organization_id,'AI isolated laboratory' FROM departments WHERE name='Лаборатория НИР'
    RETURNING id
)
INSERT INTO users (department_id,role_id,full_name,login,password_hash)
SELECT department.id,u.role_id,'Isolated integration researcher','ai-isolated',u.password_hash
FROM department CROSS JOIN users u WHERE u.login='researcher';`)
	if err != nil {
		t.Fatalf("seed AI authorization users: %v", err)
	}
	peer := loginAIClient(t, server.URL, "ai-peer", "Researcher123!")
	isolated := loginAIClient(t, server.URL, "ai-isolated", "Researcher123!")
	status, _, body := owner.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	dictionaries := decodeObject(t, body)
	typeID := firstDictionaryID(t, dictionaries, "research_types")
	waterID := firstDictionaryID(t, dictionaries, "water_bodies")
	createCard := func(t *testing.T, client *apiClient, title string) int {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
			"research_type_id": typeID, "water_body_id": waterID, "title": title,
		})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		return responseID(t, body)
	}
	cardID := createCard(t, owner, "AI searchable target")
	emptyCardID := createCard(t, owner, "AI empty context")
	peerCardID := createCard(t, peer, "AI searchable peer")
	isolatedCardID := createCard(t, isolated, "AI searchable isolated")
	process := func(t *testing.T, client *apiClient, cardID, attachmentID int, want int) map[string]any {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, aiProcessPath(cardID, attachmentID), map[string]any{})
		assertAIHTTPStatus(t, status, want, body)
		return decodeObject(t, body)
	}

	var docID, csvID int
	if !t.Run("authenticated DOCX and CSV uploads index local vectors", func(t *testing.T) {
		doc := integrationDOCX(t)
		anonymous := newAPIClient(t, server.URL)
		status, body := uploadAIFile(t, anonymous, cardID, "anonymous.docx", integrationDOCXType, doc)
		assertAIHTTPStatus(t, status, http.StatusUnauthorized, body)
		status, body = uploadAIFile(t, owner, cardID, "research.docx", integrationDOCXType, doc)
		assertAIHTTPStatus(t, status, http.StatusCreated, body)
		docID = responseID(t, body)
		assertAIEmbeddingCount(t, h, docID, 0)
		result := process(t, owner, cardID, docID, http.StatusOK)
		assertAITerminalResponse(t, result, "document-ner-v1")
		assertAIEmbeddingCount(t, h, docID, 2)
		assertAILifecycle(t, h, result, "succeeded")
		status, body = uploadAIFile(t, owner, cardID, "research.csv", "text/csv", []byte("species,count\nSalmo salar,12\n"))
		assertAIHTTPStatus(t, status, http.StatusCreated, body)
		csvID = responseID(t, body)
		result = process(t, owner, cardID, csvID, http.StatusOK)
		assertAITerminalResponse(t, result, "document-ner-v1")
		assertAIEmbeddingCount(t, h, csvID, 1)
		status, _, body = owner.request(t, http.MethodGet, fmt.Sprintf("/api/v1/attachments/%d", docID), nil)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		if !bytes.Equal(body, doc) {
			t.Fatal("processing changed the original attachment content")
		}
	}) {
		return
	}

	// Other owners' draft chunks must not enter researcher retrieval; managers
	// may retrieve their laboratory's chunks, and administrators may retrieve all.
	for _, fixture := range []struct {
		client *apiClient
		cardID int
	}{{peer, peerCardID}, {isolated, isolatedCardID}} {
		status, body := uploadAIFile(t, fixture.client, fixture.cardID, "private.csv", "text/csv", []byte("private,value\nsecret,1\n"))
		assertAIHTTPStatus(t, status, http.StatusCreated, body)
		process(t, fixture.client, fixture.cardID, responseID(t, body), http.StatusOK)
	}

	t.Run("repeat processing replaces chunks without duplicate or stale rows", func(t *testing.T) {
		before := aiEmbeddingSnapshot(t, h, docID)
		fake.mu.Lock()
		fake.replacement = true
		fake.mu.Unlock()
		result := process(t, owner, cardID, docID, http.StatusOK)
		assertAITerminalResponse(t, result, "document-ner-v1")
		assertAIEmbeddingCount(t, h, docID, 1)
		after := aiEmbeddingSnapshot(t, h, docID)
		if bytes.Equal(before, after) || !bytes.Contains(after, []byte("replacement salmon evidence")) {
			t.Fatalf("index was not replaced: before=%s after=%s", before, after)
		}
		process(t, owner, cardID, docID, http.StatusOK)
		if repeated := aiEmbeddingSnapshot(t, h, docID); !bytes.Equal(after, repeated) {
			t.Fatalf("repeat processing changed indexed content: before=%s after=%s", after, repeated)
		}
	})

	t.Run("cosine ranking card scope and role department isolation", func(t *testing.T) {
		for _, scenario := range []struct {
			name   string
			client *apiClient
			cards  map[int]bool
		}{
			{"researcher", owner, map[int]bool{cardID: true}},
			{"manager", manager, map[int]bool{cardID: true, peerCardID: true}},
			{"admin", admin, map[int]bool{cardID: true, peerCardID: true, isolatedCardID: true}},
		} {
			t.Run(scenario.name, func(t *testing.T) {
				status, _, body := scenario.client.request(t, http.MethodPost, "/api/v1/ai/retrieval", map[string]any{"query": "salmon evidence", "limit": 20})
				assertAIHTTPStatus(t, status, http.StatusOK, body)
				result := decodeObject(t, body)
				assertAITerminalResponse(t, result, "retrieval-v1")
				sources := aiObjects(t, result, "sources")
				seen := map[int]bool{}
				previous := -1.0
				for i, source := range sources {
					id := aiInt(t, source, "research_card_id")
					if !scenario.cards[id] {
						t.Fatalf("unauthorized card %d in %s retrieval: %s", id, scenario.name, body)
					}
					seen[id] = true
					distance, ok := source["distance"].(float64)
					if !ok || distance < previous || aiInt(t, source, "rank") != i+1 {
						t.Fatalf("sources are not ranked by cosine distance: %s", body)
					}
					previous = distance
					if source["provenance"] == nil || !strings.HasPrefix(fmt.Sprint(source["id"]), "chunk:") {
						t.Fatalf("retrieval lacks verified provenance: %s", body)
					}
				}
				if len(seen) != len(scenario.cards) {
					t.Fatalf("retrieval omitted visible cards: got=%v want=%v body=%s", seen, scenario.cards, body)
				}
			})
		}
		status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/retrieval", map[string]any{"query": "salmon", "research_card_id": cardID, "limit": 2})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		sources := aiObjects(t, decodeObject(t, body), "sources")
		if len(sources) != 2 || aiInt(t, sources[0], "attachment_id") != docID || aiInt(t, sources[1], "attachment_id") != csvID {
			t.Fatalf("expected exact vector before 0.8 cosine match: %s", body)
		}
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/retrieval", map[string]any{"query": "private", "research_card_id": isolatedCardID})
		if status != http.StatusNotFound && status != http.StatusForbidden {
			t.Fatalf("unauthorized card scope status=%d body=%s", status, body)
		}
		status, _, body = owner.request(t, http.MethodPost, aiProcessPath(isolatedCardID, docID), map[string]any{})
		if status != http.StatusNotFound && status != http.StatusForbidden {
			t.Fatalf("cross-card attachment process status=%d body=%s", status, body)
		}
	})

	t.Run("RAG uses authorized database provenance and rejects source spoofing", func(t *testing.T) {
		status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", map[string]any{"query": "salmon", "research_card_id": cardID, "limit": 2})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		result := decodeObject(t, body)
		assertAITerminalResponse(t, result, "rag-v2")
		if result["answer"] != "Verified salmon answer" {
			t.Fatalf("RAG answer missing: %s", body)
		}
		sources := aiObjects(t, result, "sources")
		if len(sources) != 1 || aiInt(t, sources[0], "research_card_id") != cardID || aiInt(t, sources[0], "attachment_id") != docID {
			t.Fatalf("RAG did not return selected verified attachment provenance: %s", body)
		}
		assertAILifecycle(t, h, result, "succeeded")
		fake.mu.Lock()
		fake.spoof = true
		fake.mu.Unlock()
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", map[string]any{"query": "salmon", "research_card_id": cardID})
		fake.mu.Lock()
		fake.spoof = false
		fake.mu.Unlock()
		assertAIHTTPStatus(t, status, http.StatusBadGateway, body)
		if bytes.Contains(body, []byte("forged private source")) {
			t.Fatalf("spoofed provider source leaked into response: %s", body)
		}
		assertAILifecycle(t, h, decodeObject(t, body), "failed")
		fake.mu.Lock()
		calls := fake.ragCalls
		fake.mu.Unlock()
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", map[string]any{"query": "no context", "research_card_id": emptyCardID})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		empty := decodeObject(t, body)
		if empty["answer"] != "" || len(aiObjects(t, empty, "sources")) != 0 || !bytes.Contains(body, []byte("no_verified_sources")) {
			t.Fatalf("empty retrieval fabricated RAG context: %s", body)
		}
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.ragCalls != calls {
			t.Fatal("empty retrieval called the answer provider")
		}
	})

	t.Run("NL filters execute against authorized cards", func(t *testing.T) {
		status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/nl-search", map[string]any{"query": "find searchable drafts"})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		result := decodeObject(t, body)
		assertAITerminalResponse(t, result, "nl-search-v2")
		items := aiObjects(t, result, "items")
		if len(items) != 1 || aiInt(t, items[0], "id") != cardID || aiInt(t, result, "total") != 1 || aiInt(t, result, "page") != 1 || aiInt(t, result, "page_size") < 1 {
			t.Fatalf("NL filters did not yield real authorized matching cards: %s", body)
		}
		filters, ok := result["filters"].(map[string]any)
		if !ok || filters["q"] != "searchable" || filters["status"] != "draft" {
			t.Fatalf("NL response lost validated filters: %s", body)
		}
		assertAILifecycle(t, h, result, "succeeded")
	})

	t.Run("conclusion receives authoritative card and indexed source context", func(t *testing.T) {
		status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/conclusion-draft", map[string]any{"research_card_id": cardID})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		result := decodeObject(t, body)
		assertAITerminalResponse(t, result, "conclusion-draft-v2")
		if result["draft"] != "Evidence-based integration draft" {
			t.Fatalf("missing conclusion draft: %s", body)
		}
		fake.mu.Lock()
		request := fake.conclusion
		fake.mu.Unlock()
		contextValue, ok := request["context"].(map[string]any)
		if !ok {
			t.Fatalf("conclusion lacks server context: %s", mustJSON(request))
		}
		card, ok := contextValue["card"].(map[string]any)
		if !ok || aiInt(t, card, "id") != cardID || card["title"] != "AI searchable target" {
			t.Fatalf("conclusion did not receive authorized card: %s", mustJSON(request))
		}
		sources := aiObjects(t, contextValue, "sources")
		if len(sources) != 2 {
			t.Fatalf("conclusion omitted indexed context: %s", mustJSON(request))
		}
		for _, source := range sources {
			if !strings.Contains(fmt.Sprint(source["text"]), "salmon") || source["provenance"] == nil {
				t.Fatalf("conclusion contains non-indexed source: %s", mustJSON(source))
			}
		}
		assertAILifecycle(t, h, result, "succeeded")
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/conclusion-draft", map[string]any{"research_card_id": isolatedCardID})
		if status != http.StatusNotFound && status != http.StatusForbidden {
			t.Fatalf("unauthorized conclusion status=%d body=%s", status, body)
		}
	})

	t.Run("images and scanned PDF remain downloadable but processing returns 415", func(t *testing.T) {
		for _, fixture := range []struct {
			name, mime string
			content    []byte
		}{
			{"scan.png", "image/png", []byte("\x89PNG\r\n\x1a\nimage fixture")},
			{"scan.jpg", "image/jpeg", []byte("\xff\xd8\xffimage fixture")},
			{"scan.pdf", "application/pdf", []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Count 0/Kids[]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF")},
		} {
			t.Run(fixture.name, func(t *testing.T) {
				status, body := uploadAIFile(t, owner, cardID, fixture.name, fixture.mime, fixture.content)
				assertAIHTTPStatus(t, status, http.StatusCreated, body)
				id := responseID(t, body)
				result := process(t, owner, cardID, id, http.StatusUnsupportedMediaType)
				if !bytes.Contains(mustJSON(result), []byte("unsupported_text_source")) {
					t.Fatalf("unsupported source lost stable error: %s", mustJSON(result))
				}
				assertAIEmbeddingCount(t, h, id, 0)
				assertAILifecycle(t, h, result, "failed")
				status, _, body = owner.request(t, http.MethodGet, fmt.Sprintf("/api/v1/attachments/%d", id), nil)
				assertAIHTTPStatus(t, status, http.StatusOK, body)
				if !bytes.Equal(body, fixture.content) {
					t.Fatal("unsupported processing altered original attachment")
				}
			})
		}
	})

	t.Run("provider outage preserves old vectors records failure and leaves CRUD available", func(t *testing.T) {
		before := aiEmbeddingSnapshot(t, h, docID)
		fake.mu.Lock()
		fake.unavailable = true
		fake.mu.Unlock()
		defer func() { fake.mu.Lock(); fake.unavailable = false; fake.mu.Unlock() }()
		result := process(t, owner, cardID, docID, http.StatusServiceUnavailable)
		assertAILifecycle(t, h, result, "failed")
		if after := aiEmbeddingSnapshot(t, h, docID); !bytes.Equal(before, after) {
			t.Fatalf("failed provider replaced existing vectors: before=%s after=%s", before, after)
		}
		for _, path := range []string{"retrieval", "rag-search", "nl-search", "conclusion-draft"} {
			payload := map[string]any{"query": "salmon", "research_card_id": cardID}
			switch path {
			case "nl-search":
				payload = map[string]any{"query": "salmon"}
			case "conclusion-draft":
				payload = map[string]any{"research_card_id": cardID}
			}
			status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/"+path, payload)
			assertAIHTTPStatus(t, status, http.StatusServiceUnavailable, body)
			assertAILifecycle(t, h, decodeObject(t, body), "failed")
		}
		newID := createCard(t, owner, "Business CRUD during AI outage")
		status, _, body := owner.request(t, http.MethodPatch, fmt.Sprintf("/api/v1/research-cards/%d/", newID), map[string]any{"title": "Updated during AI outage"})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		status, _, body = owner.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", newID), nil)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		if !bytes.Contains(body, []byte("Updated during AI outage")) {
			t.Fatalf("CRUD failed while AI unavailable: %s", body)
		}
		status, body = uploadAIFile(t, owner, newID, "outage.csv", "text/csv", []byte("value\n1\n"))
		assertAIHTTPStatus(t, status, http.StatusCreated, body)
		assertAIEmbeddingCount(t, h, responseID(t, body), 0)
	})
}

func loginAIClient(t *testing.T, base, login, password string) *apiClient {
	t.Helper()
	client := newAPIClient(t, base)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": login, "password": password})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	return client
}

func aiProcessPath(cardID, attachmentID int) string {
	return fmt.Sprintf("/api/v1/research-cards/%d/attachments/%d/process", cardID, attachmentID)
}

func uploadAIFile(t *testing.T, client *apiClient, cardID int, name, mime string, content []byte) (status int, contents []byte) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	header.Set("Content-Type", mime)
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	if _, err = part.Write(content); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err = writer.Close(); err != nil {
		t.Fatalf("close multipart form: %v", err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, fmt.Sprintf("%s/api/v1/research-cards/%d/attachments", client.base, cardID), &body)
	if err != nil {
		t.Fatalf("create upload request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.client.Do(req)
	if err != nil {
		t.Fatalf("upload attachment: %v", err)
	}
	defer resp.Body.Close()
	contents, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read upload response: %v", err)
	}
	return resp.StatusCode, contents
}

func integrationDOCX(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range []struct{ name, text string }{
		{"[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Salmon evidence from integration research.</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:sectPr/></w:body></w:document>`},
	} {
		part, err := writer.Create(entry.name)
		if err != nil {
			t.Fatalf("create DOCX member: %v", err)
		}
		if _, err := io.WriteString(part, entry.text); err != nil {
			t.Fatalf("write DOCX member: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close DOCX: %v", err)
	}
	return buffer.Bytes()
}

func assertAIHTTPStatus(t *testing.T, got, want int, body []byte) {
	t.Helper()
	if got != want {
		t.Fatalf("HTTP status=%d want=%d body=%s", got, want, body)
	}
}

func aiInt(t *testing.T, object map[string]any, key string) int {
	t.Helper()
	number, ok := object[key].(float64)
	if !ok || number != float64(int(number)) {
		t.Fatalf("%q is not an integer: %s", key, mustJSON(object))
	}
	return int(number)
}

func aiObjects(t *testing.T, object map[string]any, key string) []map[string]any {
	t.Helper()
	values, ok := object[key].([]any)
	if !ok {
		t.Fatalf("%q is not an array: %s", key, mustJSON(object))
	}
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		item, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("%q contains a non-object: %s", key, mustJSON(object))
		}
		result = append(result, item)
	}
	return result
}

func assertAITerminalResponse(t *testing.T, result map[string]any, version string) {
	t.Helper()
	if result["status"] != "succeeded" || result["pipeline_version"] != version || aiInt(t, result, "request_id") < 1 || result["model"] == "" || result["model"] == nil {
		t.Fatalf("incomplete terminal AI response: %s", mustJSON(result))
	}
}

func assertAIEmbeddingCount(t *testing.T, h *integrationHarness, attachmentID, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var count, dimensions, distinct int
	var invalid int
	err := h.pool.QueryRow(ctx, `SELECT count(*)::int,COALESCE(min(vector_dims(embedding)),0)::int,count(DISTINCT chunk_number)::int,
count(*) FILTER (WHERE model_name<>$2 OR pipeline_version<>'embedding-v1' OR content_hash IS NULL OR source_text IS NULL OR research_card_id IS NOT NULL OR generated_document_id IS NOT NULL)::int
FROM document_embeddings WHERE attachment_id=$1`, attachmentID, integrationEmbeddingModel).Scan(&count, &dimensions, &distinct, &invalid)
	if err != nil {
		t.Fatalf("query attachment embeddings: %v", err)
	}
	if count != want || distinct != want || invalid != 0 || (want > 0 && dimensions != 384) {
		t.Fatalf("attachment %d chunks=%d distinct=%d dimensions=%d invalid=%d want=%d", attachmentID, count, distinct, dimensions, invalid, want)
	}
}

func aiEmbeddingSnapshot(t *testing.T, h *integrationHarness, attachmentID int) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var snapshot []byte
	err := h.pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('chunk',chunk_number,'text',source_text,'hash',content_hash,'embedding',embedding::text,'model',model_name,'pipeline',pipeline_version) ORDER BY chunk_number),'[]'::jsonb) FROM document_embeddings WHERE attachment_id=$1`, attachmentID).Scan(&snapshot)
	if err != nil {
		t.Fatalf("snapshot indexed chunks: %v", err)
	}
	return snapshot
}

func assertAILifecycle(t *testing.T, h *integrationHarness, result map[string]any, want string) {
	t.Helper()
	id := aiInt(t, result, "request_id")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var requestStatus, resultStatus, model, version string
	var finished, prompt, failure, audit bool
	err := h.pool.QueryRow(ctx, `SELECT r.status,x.status,x.model_name,x.pipeline_version,r.finished_at IS NOT NULL,
EXISTS(SELECT 1 FROM ai_prompt_versions p WHERE p.id=r.prompt_version_id AND p.operation_type=r.operation_type),
COALESCE(r.failure_code,'')<>'' AND x.error_code=r.failure_code,
EXISTS(SELECT 1 FROM audit_logs a WHERE a.entity_name='ai_requests' AND a.entity_id=r.id::text
AND a.action='ai_operation' AND a.metadata->>'status'=r.status AND a.request_correlation_id IS NOT NULL)
FROM ai_requests r JOIN ai_results x ON x.ai_request_id=r.id WHERE r.id=$1`, id).Scan(&requestStatus, &resultStatus, &model, &version, &finished, &prompt, &failure, &audit)
	if err != nil {
		t.Fatalf("query AI request %d lifecycle: %v", id, err)
	}
	if requestStatus != want || resultStatus != want || model == "" || version == "" || !finished || !prompt || !audit || (want == "failed" && !failure) {
		t.Fatalf("AI %d lifecycle request=%s result=%s model=%q pipeline=%q finished=%v prompt=%v failure=%v audit=%v", id, requestStatus, resultStatus, model, version, finished, prompt, failure, audit)
	}
}

// integrationAI is deterministic and does not load a model or call an LLM.
// A mutex also protects handler state when the race detector is enabled.
type integrationAI struct {
	t           *testing.T
	mu          sync.Mutex
	replacement bool
	unavailable bool
	spoof       bool
	ragCalls    int
	conclusion  map[string]any
}

func (f *integrationAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	respond := func(status int, value any) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(value) }
	if r.Method != http.MethodPost {
		f.t.Errorf("unexpected AI method %s", r.Method)
		respond(http.StatusMethodNotAllowed, map[string]any{"error": "unexpected method"})
		return
	}
	if f.unavailable {
		respond(http.StatusServiceUnavailable, map[string]any{"detail": map[string]any{"status": "failed", "code": "provider_unavailable", "message": "Deterministic AI outage", "model": "integration-llm", "pipeline_version": "document-ner-v1"}})
		return
	}
	if r.URL.Path == "/v1/document-process" {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			f.t.Errorf("invalid document multipart: %v", err)
			respond(http.StatusBadRequest, map[string]any{"error": "invalid multipart"})
			return
		}
		defer r.MultipartForm.RemoveAll()
		file, header, err := r.FormFile("file")
		if err != nil {
			f.t.Errorf("missing document file: %v", err)
			respond(400, map[string]any{"error": "file required"})
			return
		}
		defer file.Close()
		content, err := io.ReadAll(file)
		if err != nil {
			f.t.Errorf("read document file: %v", err)
			respond(400, map[string]any{"error": "read failed"})
			return
		}
		cardID, cardErr := strconv.Atoi(r.FormValue("research_card_id"))
		attachmentID, attachmentErr := strconv.Atoi(r.FormValue("attachment_id"))
		hash := aiHash(content)
		if cardErr != nil || attachmentErr != nil || cardID < 1 || attachmentID < 1 || r.FormValue("sha256") != hash {
			f.t.Errorf("document metadata invalid: card=%q attachment=%q sha256=%q expected=%s", r.FormValue("research_card_id"), r.FormValue("attachment_id"), r.FormValue("sha256"), hash)
			respond(400, map[string]any{"error": "invalid metadata"})
			return
		}
		mime := header.Header.Get("Content-Type")
		if strings.HasPrefix(mime, "image/") || mime == "application/pdf" {
			respond(http.StatusUnsupportedMediaType, map[string]any{"detail": map[string]any{"status": "failed", "error": map[string]any{"code": "unsupported_text_source", "message": "No extractable text layer"}, "pipeline_version": "document-ner-v1", "model": integrationNERModel, "ner_model": integrationNERModel, "embedding_model": integrationEmbeddingModel, "dimensions": 384}})
			return
		}
		texts := []string{"salmon CSV evidence"}
		if mime == integrationDOCXType {
			texts = []string{"salmon primary evidence", "salmon secondary evidence"}
			if f.replacement {
				texts = []string{"replacement salmon evidence"}
			}
		}
		chunks := make([]map[string]any, 0, len(texts))
		for i, text := range texts {
			vector := integrationVector(0)
			if mime == "text/csv" {
				vector[0], vector[1] = 0.8, 0.6
			}
			chunks = append(chunks, map[string]any{
				"id": fmt.Sprintf("attachment:%d:chunk:%d", attachmentID, i), "chunk_number": i, "text": text,
				"char_start": 0, "char_end": len(text), "content_hash": aiHash([]byte(text)), "embedding": vector,
				"entities": []any{}, "provenance": map[string]any{"research_card_id": cardID, "attachment_id": attachmentID, "file_name": header.Filename, "sha256": hash, "chunk_id": fmt.Sprintf("attachment:%d:chunk:%d", attachmentID, i), "chunk_number": i, "char_start": 0, "char_end": len(text), "approved": false},
			})
		}
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "document-ner-v1", "model": integrationNERModel, "ner_model": integrationNERModel, "embedding_model": integrationEmbeddingModel, "dimensions": 384, "sha256": hash, "content_hash": hash, "chunks": chunks, "entities": []any{}, "warnings": []any{}, "provenance": map[string]any{"attachment_id": attachmentID, "research_card_id": cardID, "sha256": hash}})
		return
	}
	var input map[string]any
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		f.t.Errorf("invalid AI JSON: %v", err)
		respond(400, map[string]any{"error": "invalid JSON"})
		return
	}
	switch r.URL.Path {
	case "/v1/embeddings":
		if text, ok := input["text"].(string); !ok || strings.TrimSpace(text) == "" {
			f.t.Error("embedding request lacks query text")
		}
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "embedding-v1", "model": integrationEmbeddingModel, "dimensions": 384, "embedding": integrationVector(0)})
	case "/v1/nl-search":
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "nl-search-v2", "model": "integration-llm", "filters": map[string]any{"q": "searchable", "status": "draft"}, "warnings": []any{}, "fallback": false})
	case "/v1/rag-search":
		f.ragCalls++
		sources, ok := input["sources"].([]any)
		if !ok || len(sources) == 0 {
			f.t.Error("RAG request lacks retrieved sources")
			respond(400, map[string]any{"error": "no sources"})
			return
		}
		selected := sources[:1]
		if f.spoof {
			selected = []any{map[string]any{"id": "chunk:999999999", "text": "forged private source", "provenance": map[string]any{"research_card_id": 999999999}}}
		}
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "rag-v2", "model": "integration-llm", "answer": "Verified salmon answer", "sources": selected, "warnings": []any{}})
	case "/v1/conclusion-draft":
		f.conclusion = input
		contextValue, _ := input["context"].(map[string]any)
		sources := contextValue["sources"]
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "conclusion-draft-v2", "prompt_version": "conclusion-draft-v2", "model": "integration-llm", "draft": "Evidence-based integration draft", "sources": sources, "warnings": []any{}})
	default:
		f.t.Errorf("unexpected internal AI route %s", r.URL.Path)
		respond(http.StatusNotFound, map[string]any{"error": "unexpected route"})
	}
}

func integrationVector(axis int) []float64 {
	vector := make([]float64, 384)
	vector[axis] = 1
	return vector
}

func aiHash(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:])
}
