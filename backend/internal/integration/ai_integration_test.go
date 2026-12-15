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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/httpapi"
	aiStore "github.com/vniro/web-mvp/backend/internal/store"
)

const integrationEmbeddingModel = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"

// This suite exercises the real gateway and PostgreSQL while replacing only the
// internal AI HTTP boundary. Extraction/model correctness belongs to AI tests.
func TestAIHTTPScenariosAgainstPostgreSQL(t *testing.T) {
	h := newIntegrationHarness(t)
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
	cardID := createCard(t, owner, "AI searchable target salmon")
	peerCardID := createCard(t, peer, "AI searchable peer salmon")
	isolatedCardID := createCard(t, isolated, "AI searchable isolated salmon")
	for _, target := range []struct {
		client *apiClient
		id     int
	}{{owner, cardID}, {peer, peerCardID}, {isolated, isolatedCardID}} {
		status, _, body := target.client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/index", target.id), nil)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		assertAILifecycle(t, h, decodeObject(t, body), "succeeded")
	}
	docID := seedAIGeneratedDocument(t, h, cardID)
	seedAIDocumentEmbedding(t, h, docID)

	t.Run("retrieval enforces card ownership and excludes generated documents", func(t *testing.T) {
		for _, scenario := range []struct {
			role  string
			login string
			cards map[int32]bool
		}{
			{"researcher", "researcher", map[int32]bool{int32(cardID): true}},
			{"lab_manager", "manager", map[int32]bool{int32(cardID): true, int32(peerCardID): true}},
			{"admin", "admin", map[int32]bool{int32(cardID): true, int32(peerCardID): true, int32(isolatedCardID): true}},
		} {
			rows := retrieveAIEmbeddings(t, h, scenario.role, scenario.login, 0)
			seen := map[int32]bool{}
			for i := range rows {
				row := &rows[i]
				if !scenario.cards[row.ResearchCardID] || row.PipelineVersion != "embedding-v1" ||
					!strings.HasPrefix(row.SourceID, "chunk:") || len(row.Provenance) == 0 {
					t.Fatalf("unexpected or unauthorized source for %s: %#v", scenario.role, row)
				}
				seen[row.ResearchCardID] = true
			}
			if len(seen) != len(scenario.cards) {
				t.Fatalf("%s retrieved cards %v, want %v", scenario.role, seen, scenario.cards)
			}
		}
		rows := retrieveAIEmbeddings(t, h, "researcher", "researcher", int32(cardID))
		if len(rows) != 1 || rows[0].GeneratedDocumentID.Valid || rows[0].Distance != 1 {
			t.Fatalf("expected only the direct card chunk, not the closer document: %#v", rows)
		}
		if rows := retrieveAIEmbeddings(t, h, "researcher", "researcher", int32(isolatedCardID)); len(rows) != 0 {
			t.Fatalf("researcher retrieved an isolated card: %#v", rows)
		}
	})

	t.Run("retrieval and RAG expose only authorized sources", func(t *testing.T) {
		payload := map[string]any{"query": "salmon", "research_card_id": cardID, "limit": 5}
		status, _, body := owner.request(t, http.MethodPost, "/api/v1/ai/retrieve", payload)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		retrieved := decodeObject(t, body)
		if retrieved["pipeline_version"] != "retrieval-v1" {
			t.Fatalf("unexpected retrieval response: %s", body)
		}
		sources := aiObjects(t, retrieved, "sources")
		if len(sources) != 1 {
			t.Fatalf("owner retrieved %d sources, want one direct card source: %s", len(sources), body)
		}
		for _, source := range sources {
			if aiInt(t, source, "research_card_id") != cardID || !strings.Contains(fmt.Sprint(source["text"]), "salmon") {
				t.Fatalf("retrieval returned an unexpected source: %s", mustJSON(source))
			}
		}
		assertAILifecycle(t, h, retrieved, "succeeded")

		for _, path := range []string{"retrieve", "rag-search"} {
			status, _, body = peer.request(t, http.MethodPost, "/api/v1/ai/"+path, payload)
			assertAIHTTPStatus(t, status, http.StatusNotFound, body)
			status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/"+path, map[string]any{"query": "salmon", "sources": []string{"chunk:1"}})
			assertAIHTTPStatus(t, status, http.StatusBadRequest, body)
		}

		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", payload)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		rag := decodeObject(t, body)
		if rag["answer"] != "Evidence-based integration answer" {
			t.Fatalf("RAG response lacks the verified answer: %s", body)
		}
		selected := aiObjects(t, rag, "sources")
		if len(selected) != 1 || aiInt(t, selected[0], "research_card_id") != cardID || selected[0]["text"] != sources[0]["text"] || selected[0]["id"] != sources[0]["id"] {
			t.Fatalf("RAG returned a non-authorized source: %s", body)
		}
		fake.mu.Lock()
		ragRequest := fake.ragInput
		fake.mu.Unlock()
		requestSources := aiObjects(t, ragRequest, "sources")
		if len(requestSources) != 1 || requestSources[0]["id"] != sources[0]["id"] {
			t.Fatalf("RAG received unexpected sources: %s", mustJSON(ragRequest))
		}
		for _, source := range requestSources {
			if !strings.Contains(fmt.Sprint(source["text"]), "salmon") {
				t.Fatalf("RAG received a source outside the indexed card: %s", mustJSON(source))
			}
		}
		assertAILifecycle(t, h, rag, "succeeded")

		foreign := retrieveAIEmbeddings(t, h, "researcher", "ai-peer", int32(peerCardID))
		if len(foreign) != 1 {
			t.Fatalf("expected one peer chunk, got %d", len(foreign))
		}
		for _, violation := range []string{"foreign", "duplicate"} {
			fake.mu.Lock()
			fake.violation = violation
			fake.foreignID = foreign[0].SourceID
			fake.mu.Unlock()
			status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", payload)
			fake.mu.Lock()
			fake.violation = ""
			fake.mu.Unlock()
			assertAIHTTPStatus(t, status, http.StatusBadGateway, body)
			assertAILifecycle(t, h, decodeObject(t, body), "failed")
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
		if !ok || aiInt(t, card, "id") != cardID || card["title"] != "AI searchable target salmon" {
			t.Fatalf("conclusion did not receive authorized card: %s", mustJSON(request))
		}
		sources := aiObjects(t, contextValue, "sources")
		if len(sources) != 1 {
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

	t.Run("provider outage preserves indexed sources and leaves CRUD available", func(t *testing.T) {
		before := aiEmbeddingSnapshot(t, h, cardID)
		fake.mu.Lock()
		fake.unavailable = true
		fake.mu.Unlock()
		defer func() { fake.mu.Lock(); fake.unavailable = false; fake.mu.Unlock() }()
		for _, path := range []string{"nl-search", "conclusion-draft", "retrieve", "rag-search"} {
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
		if after := aiEmbeddingSnapshot(t, h, cardID); !bytes.Equal(before, after) {
			t.Fatalf("provider outage changed stored vectors: before=%s after=%s", before, after)
		}
		newID := createCard(t, owner, "Business CRUD during AI outage")
		status, _, body := owner.request(t, http.MethodPatch, fmt.Sprintf("/api/v1/research-cards/%d/", newID), map[string]any{"title": "Updated during AI outage"})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		status, _, body = owner.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", newID), nil)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		if !bytes.Contains(body, []byte("Updated during AI outage")) {
			t.Fatalf("CRUD failed while AI unavailable: %s", body)
		}
	})

	t.Run("manager and admin contexts obey scope and active ownership", func(t *testing.T) {
		manager := loginAIClient(t, server.URL, "manager", "Manager123!")
		admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
		check := func(client *apiClient, want ...int) {
			t.Helper()
			allowed := make(map[int]bool, len(want))
			for _, id := range want {
				allowed[id] = true
			}
			retrievedByID := make(map[string]map[string]any)
			retrievedIDs := make([]string, 0, len(want))
			for _, path := range []string{"retrieve", "rag-search"} {
				status, _, body := client.request(t, http.MethodPost, "/api/v1/ai/"+path, map[string]any{"query": "salmon"})
				assertAIHTTPStatus(t, status, http.StatusOK, body)
				result := decodeObject(t, body)
				sources := aiObjects(t, result, "sources")
				if path == "retrieve" {
					if len(sources) != len(want) {
						t.Fatalf("%s sources=%d want %d", path, len(sources), len(want))
					}
					for _, source := range sources {
						provenance, ok := source["provenance"].(map[string]any)
						if !ok || !allowed[aiInt(t, provenance, "research_card_id")] {
							t.Fatalf("%s returned an unauthorized source: %s", path, mustJSON(source))
						}
						id, ok := source["id"].(string)
						if !ok || id == "" || source["text"] == "" || aiInt(t, source, "chunk_number") < 0 {
							t.Fatalf("%s returned an incomplete source: %s", path, mustJSON(source))
						}
						retrievedIDs = append(retrievedIDs, id)
						retrievedByID[id] = source
					}
					provenance, ok := result["provenance"].(map[string]any)
					if !ok {
						t.Fatalf("%s omitted provenance: %s", path, body)
					}
					sourceIDs, ok := provenance["source_ids"].([]any)
					if !ok || len(sourceIDs) != len(retrievedIDs) {
						t.Fatalf("%s provenance IDs do not match returned sources: %s", path, body)
					}
					for index, sourceID := range sourceIDs {
						if sourceID != retrievedIDs[index] {
							t.Fatalf("%s provenance source %d=%v want %q", path, index, sourceID, retrievedIDs[index])
						}
					}
					continue
				}
				fake.mu.Lock()
				ragRequest := fake.ragInput
				fake.mu.Unlock()
				requestSources := aiObjects(t, ragRequest, "sources")
				for _, source := range append(sources, requestSources...) {
					id, ok := source["id"].(string)
					expected, exists := retrievedByID[id]
					provenance, validProvenance := source["provenance"].(map[string]any)
					chunkNumber, hasChunkNumber := source["chunk_number"]
					if !hasChunkNumber {
						chunkNumber = provenance["chunk_number"]
					}
					if !ok || !exists || source["text"] != expected["text"] || chunkNumber != expected["chunk_number"] ||
						!validProvenance || !allowed[aiInt(t, provenance, "research_card_id")] {
						t.Fatalf("%s used a source outside the authorized retrieval: %s", path, mustJSON(source))
					}
				}
				provenance, ok := result["provenance"].(map[string]any)
				if !ok {
					t.Fatalf("%s omitted provenance: %s", path, body)
				}
				sourceIDs, ok := provenance["source_ids"].([]any)
				if !ok || len(sourceIDs) != len(sources) {
					t.Fatalf("%s provenance IDs do not match answer sources: %s", path, body)
				}
				for index, source := range sources {
					if sourceIDs[index] != source["id"] {
						t.Fatalf("%s provenance source %d=%v want %v", path, index, sourceIDs[index], source["id"])
					}
				}
			}
		}
		check(owner, cardID)
		check(peer, peerCardID)
		check(manager, peerCardID, cardID)
		check(admin, peerCardID, cardID, isolatedCardID)

		var peerID int
		if err := h.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE login='ai-peer'`).Scan(&peerID); err != nil {
			t.Fatalf("find AI peer user: %v", err)
		}
		status, _, body := admin.request(t, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/deactivate", peerID), nil)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		for _, scenario := range []struct {
			path string
			body map[string]any
		}{
			{fmt.Sprintf("/api/v1/research-cards/%d/index", peerCardID), map[string]any{}},
			{"/api/v1/ai/retrieve", map[string]any{"query": "salmon"}},
			{"/api/v1/ai/rag-search", map[string]any{"query": "salmon"}},
			{"/api/v1/ai/conclusion-draft", map[string]any{"research_card_id": peerCardID}},
		} {
			status, _, body = peer.request(t, http.MethodPost, scenario.path, scenario.body)
			assertAIHTTPStatus(t, status, http.StatusUnauthorized, body)
		}
		status, _, body = peer.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": "ai-peer", "password": "Researcher123!"})
		assertAIHTTPStatus(t, status, http.StatusUnauthorized, body)
		check(manager, cardID)
		check(admin, cardID, isolatedCardID)
	})

}
func TestVisibleCardIndexReplacementIsAtomic(t *testing.T) {
	h := newIntegrationHarness(t)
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
	apiServer := httptest.NewServer(httpapi.NewHandler(h.pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(apiServer.Close)

	owner := loginAIClient(t, apiServer.URL, "researcher", "Researcher123!")
	ctx := t.Context()
	if _, err := h.pool.Exec(ctx, `
INSERT INTO users (department_id,role_id,full_name,login,password_hash)
SELECT department_id,role_id,'AI index peer','ai-index-peer',password_hash FROM users WHERE login='researcher';`); err != nil {
		t.Fatalf("seed peer researcher: %v", err)
	}
	peer := loginAIClient(t, apiServer.URL, "ai-index-peer", "Researcher123!")
	status, _, body := owner.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	dictionaries := decodeObject(t, body)
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": firstDictionaryID(t, dictionaries, "research_types"),
		"water_body_id":    firstDictionaryID(t, dictionaries, "water_bodies"),
		"title":            "Visible card index target",
		"conclusion":       strings.Repeat("Long research evidence. ", 600),
	})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	cardID := responseID(t, body)
	path := fmt.Sprintf("/api/v1/research-cards/%d/index", cardID)
	status, _, body = peer.request(t, http.MethodPost, path, map[string]any{})
	if status != http.StatusNotFound {
		t.Fatalf("hidden card index status=%d body=%s", status, body)
	}
	fake.mu.Lock()
	emptySearchCalls := fake.ragSearchCalls
	fake.mu.Unlock()
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", map[string]any{"query": "salmon"})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	empty := decodeObject(t, body)
	if len(aiObjects(t, empty, "sources")) != 0 || empty["answer"] != "" || !bytes.Contains(body, []byte(`"no_verified_sources"`)) || bytes.Contains(body, []byte(`"stale_index"`)) {
		t.Fatalf("unexpected empty-index response: %s", body)
	}
	assertAILifecycle(t, h, empty, "succeeded")
	fake.mu.Lock()
	emptySearchCallsAfter := fake.ragSearchCalls
	fake.mu.Unlock()
	if emptySearchCallsAfter != emptySearchCalls {
		t.Fatalf("empty search called RAG provider: calls %d -> %d", emptySearchCalls, emptySearchCallsAfter)
	}
	status, _, body = owner.request(t, http.MethodPost, path, map[string]any{})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	result := decodeObject(t, body)
	firstChunks := aiInt(t, result, "indexed_chunks")
	if firstChunks <= 20 {
		t.Fatalf("expected multiple retrieval pages of chunks: %s", body)
	}
	assertAILifecycle(t, h, result, "succeeded")
	var storedChunks int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM document_embeddings WHERE research_card_id=$1`, cardID).Scan(&storedChunks); err != nil {
		t.Fatalf("count indexed chunks: %v", err)
	}
	if storedChunks != firstChunks {
		t.Fatalf("stored chunks=%d, response indexed_chunks=%d", storedChunks, firstChunks)
	}
	before := aiEmbeddingSnapshot(t, h, cardID)
	owner = loginAIClient(t, apiServer.URL, "researcher", "Researcher123!")
	status, _, body = owner.request(t, http.MethodPost, path, nil)
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	if !bytes.Equal(before, aiEmbeddingSnapshot(t, h, cardID)) {
		t.Fatal("indexing unchanged content replaced existing source IDs")
	}
	query := map[string]any{"query": "research", "research_card_id": cardID, "limit": 1}
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/retrieve", query)
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	if len(aiObjects(t, decodeObject(t, body), "sources")) != 1 {
		t.Fatal("missing persisted index after new session")
	}
	status, _, body = owner.request(t, http.MethodPatch, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), map[string]any{"conclusion": strings.Repeat("Long research evidence. ", 600) + "changed tail"})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	for _, endpoint := range []string{"retrieve", "rag-search"} {
		fake.mu.Lock()
		staleSearchCalls := fake.ragSearchCalls
		fake.mu.Unlock()
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/"+endpoint, query)
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		result := decodeObject(t, body)
		if len(aiObjects(t, result, "sources")) != 0 || !bytes.Contains(body, []byte(`"no_verified_sources"`)) || !bytes.Contains(body, []byte(`"stale_index"`)) || (endpoint == "rag-search" && result["answer"] != "") {
			t.Fatalf("%s exposed unchanged prefix of edited card: %s", endpoint, body)
		}
		if endpoint == "rag-search" {
			fake.mu.Lock()
			staleSearchCallsAfter := fake.ragSearchCalls
			fake.mu.Unlock()
			if staleSearchCallsAfter != staleSearchCalls {
				t.Fatalf("stale search called RAG provider: calls %d -> %d", staleSearchCalls, staleSearchCallsAfter)
			}
		}
	}
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/conclusion-draft", map[string]any{"research_card_id": cardID})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	fake.mu.Lock()
	conclusionContext, _ := fake.conclusion["context"].(map[string]any)
	calledRAG := fake.ragInput != nil
	fake.mu.Unlock()
	if calledRAG || len(aiObjects(t, conclusionContext, "sources")) != 0 {
		t.Fatal("stale chunks reached the provider")
	}

	status, _, body = owner.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": firstDictionaryID(t, dictionaries, "research_types"),
		"water_body_id":    firstDictionaryID(t, dictionaries, "water_bodies"),
		"title":            "Fresh fallback evidence",
	})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	fallbackID := responseID(t, body)
	status, _, body = owner.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/index", fallbackID), nil)
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	for _, endpoint := range []string{"retrieve", "rag-search"} {
		status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/"+endpoint, map[string]any{"query": "research", "limit": 1})
		assertAIHTTPStatus(t, status, http.StatusOK, body)
		sources := aiObjects(t, decodeObject(t, body), "sources")
		if len(sources) != 1 || aiInt(t, sources[0], "research_card_id") != fallbackID || aiInt(t, sources[0], "rank") != 1 {
			t.Fatalf("%s failed to fill limit after stale rows: %s", endpoint, body)
		}
	}
	t.Run("nested data invalidate all fragments", func(t *testing.T) {
		var measurementID int
		if err := h.pool.QueryRow(t.Context(), `
WITH sample AS (
    INSERT INTO fish_samples(research_card_id,fish_species_id,sanitary_status_id)
    SELECT $1,f.id,st.id FROM fish_species f CROSS JOIN sanitary_statuses st
    WHERE f.code='demo-fish' AND st.code='not_set' RETURNING id
), method AS (
    INSERT INTO research_card_methods(research_card_id,method_id,note)
    SELECT $1,id,'Method bibliography' FROM research_methods WHERE code='demo_method'
), finding AS (
    INSERT INTO parasitology_findings(fish_sample_id,parasite_id,localization_id,infected_count)
    SELECT s.id,p.id,l.id,2 FROM sample s CROSS JOIN parasites p CROSS JOIN organ_localizations l
    WHERE p.code='demo_parasite' AND l.code='gills'
)
INSERT INTO indicator_measurements(fish_sample_id,indicator_id,value_qualifier,numeric_value,raw_display_value)
SELECT s.id,i.id,'exact',0.15,'0,15' FROM sample s CROSS JOIN indicator_definitions i WHERE i.code='demo_indicator'
RETURNING id`, fallbackID).Scan(&measurementID); err != nil {
			t.Fatal(err)
		}
		payload := map[string]any{"query": "research", "research_card_id": fallbackID}
		checkStale := func() {
			t.Helper()
			code, _, response := owner.request(t, http.MethodPost, "/api/v1/ai/retrieve", payload)
			assertAIHTTPStatus(t, code, http.StatusOK, response)
			if len(aiObjects(t, decodeObject(t, response), "sources")) != 0 || !bytes.Contains(response, []byte(`"stale_index"`)) {
				t.Fatal("nested edit left old sources searchable")
			}
		}
		checkStale()
		code, _, response := owner.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/index", fallbackID), nil)
		assertAIHTTPStatus(t, code, http.StatusOK, response)
		snapshot := strings.ToLower(string(aiEmbeddingSnapshot(t, h, fallbackID)))
		for _, expected := range []string{"method bibliography", "жабры", "демонстрационный показатель", "0.15", "без единицы"} {
			if !strings.Contains(snapshot, expected) {
				t.Fatalf("missing %q from indexed projection", expected)
			}
		}
		if _, err := h.pool.Exec(t.Context(), `UPDATE indicator_measurements SET numeric_value=0.25 WHERE id=$1`, measurementID); err != nil {
			t.Fatal(err)
		}
		checkStale()
	})
	const replacementTitle = "Fresh re-indexed card"
	status, _, body = owner.request(t, http.MethodPatch, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), map[string]any{"title": replacementTitle, "conclusion": "Short conclusion"})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	status, _, body = owner.request(t, http.MethodPost, path, map[string]any{})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	replacement := decodeObject(t, body)
	if aiInt(t, replacement, "indexed_chunks") != 1 {
		t.Fatalf("shorter replacement retained old tail: %s", body)
	}
	assertAILifecycle(t, h, replacement, "succeeded")
	fake.mu.Lock()
	verifiedRAGCalls := fake.ragSearchCalls
	fake.mu.Unlock()
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/ai/rag-search", map[string]any{"query": "research", "research_card_id": cardID, "limit": 1})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	verifiedRAG := decodeObject(t, body)
	verifiedSources := aiObjects(t, verifiedRAG, "sources")
	if len(verifiedSources) != 1 || aiInt(t, verifiedSources[0], "research_card_id") != cardID || !strings.Contains(fmt.Sprint(verifiedSources[0]["text"]), replacementTitle) {
		t.Fatalf("successful RAG did not return the re-indexed source: %s", body)
	}
	fake.mu.Lock()
	verifiedRAGCallsAfter := fake.ragSearchCalls
	fake.mu.Unlock()
	if verifiedRAGCallsAfter != verifiedRAGCalls+1 {
		t.Fatalf("successful search RAG calls=%d want %d", verifiedRAGCallsAfter, verifiedRAGCalls+1)
	}
	after := aiEmbeddingSnapshot(t, h, cardID)
	if bytes.Equal(before, after) || !bytes.Contains(after, []byte(replacementTitle)) || bytes.Contains(after, []byte("Visible card index target")) {
		t.Fatalf("successful re-index did not replace stale source text: before=%s after=%s", before, after)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM document_embeddings WHERE research_card_id=$1`, cardID).Scan(&storedChunks); err != nil {
		t.Fatalf("count replacement chunks: %v", err)
	}
	if storedChunks != aiInt(t, replacement, "indexed_chunks") {
		t.Fatalf("replacement stored chunks=%d, response indexed_chunks=%d", storedChunks, aiInt(t, replacement, "indexed_chunks"))
	}
	before = after
	status, _, body = owner.request(t, http.MethodPatch, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), map[string]any{"title": "Updated before failure"})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	fake.mu.Lock()
	fake.duringBatch = func() {
		if _, err := h.pool.Exec(t.Context(), `UPDATE research_cards SET title='Changed while indexing' WHERE id=$1`, cardID); err != nil {
			t.Error(err)
		}
	}
	fake.mu.Unlock()
	status, _, body = owner.request(t, http.MethodPost, path, nil)
	assertAIHTTPStatus(t, status, http.StatusConflict, body)
	assertAILifecycle(t, h, decodeObject(t, body), "failed")
	if !bytes.Equal(before, aiEmbeddingSnapshot(t, h, cardID)) {
		t.Fatal("concurrent edit replaced the previous index")
	}
	fake.mu.Lock()
	fake.unavailable = true
	fake.mu.Unlock()
	status, _, body = owner.request(t, http.MethodPost, path, map[string]any{})
	assertAIHTTPStatus(t, status, http.StatusServiceUnavailable, body)
	assertAILifecycle(t, h, decodeObject(t, body), "failed")
	if after := aiEmbeddingSnapshot(t, h, cardID); !bytes.Equal(before, after) {
		t.Fatalf("failed re-index changed stored vectors: before=%s after=%s", before, after)
	}
}

func loginAIClient(t *testing.T, base, login, password string) *apiClient {
	t.Helper()
	client := newAPIClient(t, base)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": login, "password": password})
	assertAIHTTPStatus(t, status, http.StatusOK, body)
	return client
}

func integrationDOCX(t *testing.T) []byte {
	return integrationDOCXWithTitle(t, "Salmon evidence from integration research.")
}

func integrationDOCXWithTitle(t *testing.T, title string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	document := `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + title + `</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:sectPr/></w:body></w:document>`
	for _, entry := range []struct{ name, text string }{
		{"[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", document},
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

func seedAIGeneratedDocument(t *testing.T, h *integrationHarness, cardID int) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var templateID, generatedBy int32
	if err := h.pool.QueryRow(ctx, `
INSERT INTO document_templates (template_type, version_number, file_name, content_type, content, sha256_hash, created_by)
SELECT 'ai-integration', 1, 'ai-integration.docx',
       'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
       decode('00', 'hex'), repeat('0', 64), id
FROM users WHERE login='researcher'
ON CONFLICT (template_type, version_number) DO UPDATE SET file_name=EXCLUDED.file_name
RETURNING id, created_by`).Scan(&templateID, &generatedBy); err != nil {
		t.Fatalf("seed generated-document template: %v", err)
	}
	var documentID int
	number := fmt.Sprintf("AI-INTEGRATION-%d", time.Now().UnixNano())
	if err := h.pool.QueryRow(ctx, `
INSERT INTO generated_documents (research_card_id, template_id, document_number, document_date,
    content_type, content, sha256_hash, generated_by, generation_metadata)
VALUES ($1, $2, $3, CURRENT_DATE,
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    decode('00', 'hex'), repeat('0', 64), $4, '{"source":"integration"}')
RETURNING id`, cardID, templateID, number, generatedBy).Scan(&documentID); err != nil {
		t.Fatalf("seed generated document: %v", err)
	}
	return documentID
}

func seedAIDocumentEmbedding(t *testing.T, h *integrationHarness, documentID int) {
	t.Helper()
	const text = "salmon generated document evidence"
	vector, err := json.Marshal(integrationVector(0))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(text))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const query = "INSERT INTO document_embeddings (generated_document_id, chunk_number, content_hash, source_text, embedding, model_name, pipeline_version) VALUES ($1, 0, $2, $3, $4::text::vector(384), $5, 'embedding-v1')"
	if _, err = h.pool.Exec(ctx, query, documentID, hex.EncodeToString(sum[:]), text, string(vector), integrationEmbeddingModel); err != nil {
		t.Fatalf("seed document embedding: %v", err)
	}
}

func retrieveAIEmbeddings(t *testing.T, h *integrationHarness, role, login string, cardID int32) []aiStore.RetrieveVisibleEmbeddingsRow {
	t.Helper()
	var userID, departmentID int32
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.pool.QueryRow(ctx, `SELECT id, COALESCE(department_id,0) FROM users WHERE login=$1`, login).Scan(&userID, &departmentID); err != nil {
		t.Fatalf("lookup %s integration user: %v", login, err)
	}
	vector := make([]string, 384)
	for i := range vector {
		vector[i] = "0"
	}
	vector[0] = "1"
	rows, err := aiStore.New(h.pool).RetrieveVisibleEmbeddings(ctx, aiStore.RetrieveVisibleEmbeddingsParams{
		QueryVector: "[" + strings.Join(vector, ",") + "]", Role: role, UserID: userID, DepartmentID: departmentID,
		CardID: cardID, ModelName: integrationEmbeddingModel, PipelineVersion: "embedding-v1", ResultLimit: 20,
	})
	if err != nil {
		t.Fatalf("retrieve %s integration sources: %v", role, err)
	}
	return rows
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

func aiEmbeddingSnapshot(t *testing.T, h *integrationHarness, cardID int) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var snapshot []byte
	err := h.pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',e.id,'chunk',e.chunk_number,'text',e.source_text,'hash',e.content_hash,'embedding',e.embedding::text,'model',e.model_name,'pipeline',e.pipeline_version) ORDER BY e.chunk_number,e.id),'[]'::jsonb) FROM document_embeddings e LEFT JOIN generated_documents gd ON gd.id=e.generated_document_id WHERE COALESCE(e.research_card_id,gd.research_card_id)=$1`, cardID).Scan(&snapshot)
	if err != nil {
		t.Fatalf("snapshot indexed sources: %v", err)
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
	t              *testing.T
	mu             sync.Mutex
	unavailable    bool
	conclusion     map[string]any
	ragInput       map[string]any
	violation      string
	foreignID      string
	duringBatch    func()
	ragSearchCalls int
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
	case "/v1/embeddings/batch":
		if f.duringBatch != nil {
			f.duringBatch()
			f.duringBatch = nil
		}
		texts, ok := input["texts"].([]any)
		if !ok || len(texts) == 0 {
			f.t.Error("embedding batch request lacks chunk texts")
			respond(http.StatusBadRequest, map[string]any{"error": "missing chunk texts"})
			return
		}
		vectors := make([][]float64, len(texts))
		for i, value := range texts {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				f.t.Error("embedding batch contains an empty chunk")
			}
			axis := 1
			if strings.Contains(text, "searchable peer") {
				axis = 0
			}
			vectors[i] = integrationVector(axis)
		}
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "embedding-v1", "model": integrationEmbeddingModel, "dimensions": 384, "embeddings": vectors})
	case "/v1/nl-search":
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "nl-search-v2", "model": "integration-llm", "filters": map[string]any{"q": "searchable", "status": "draft"}, "warnings": []any{}, "fallback": false})
	case "/v1/conclusion-draft":
		f.conclusion = input
		contextValue, _ := input["context"].(map[string]any)
		sources := contextValue["sources"]
		respond(http.StatusOK, map[string]any{"status": "succeeded", "pipeline_version": "conclusion-draft-v2", "prompt_version": "conclusion-draft-v2", "model": "integration-llm", "draft": "Evidence-based integration draft", "sources": sources, "warnings": []any{}})
	case "/v1/rag-search":
		f.ragSearchCalls++
		sources, ok := input["sources"].([]any)
		if !ok {
			f.t.Error("RAG request lacks server-authorized sources")
		}
		f.ragInput = input
		selected := []any{}
		if len(sources) > 0 {
			first, _ := sources[0].(map[string]any)
			selected = append(selected, map[string]any{"id": first["id"], "text": "tampered", "provenance": "forged"})
			switch f.violation {
			case "foreign":
				selected = []any{map[string]any{"id": f.foreignID}}
			case "duplicate":
				selected = append(selected, sources[0])
			}
		}
		respond(http.StatusOK, map[string]any{
			"status": "succeeded", "pipeline_version": "rag-v2", "model": "integration-llm",
			"answer": "Evidence-based integration answer", "sources": selected, "warnings": []any{},
		})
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
