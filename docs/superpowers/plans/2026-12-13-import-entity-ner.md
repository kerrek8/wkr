# Import-Entity NER Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `subagent-driven-development` or `executing-plans` to implement this plan task-by-task. Steps use checkbox syntax for tracking.

**Goal:** Add a private AI endpoint that extracts generic named entities from imported DOCX files and include its advisory result in Go `validate_only` import reports.

**Architecture:** FastAPI gets a dedicated extraction-only route and versioned response; it reuses DOCX text extraction, chunking, and the existing NER model without computing embeddings. Go calls it through the existing bounded AI transport after local parsing, outside database transactions, and stores valid entities or a warning in the import report; local validation remains authoritative.

**Tech Stack:** Python 3.12, FastAPI, Pydantic, existing extraction/NER providers; Go, net/http, PostgreSQL/pgx, existing import store and integration harness.

**Spec:** `docs/superpowers/specs/import-entity-ner-integration-design.md`

## Global Constraints

- Internal FastAPI contracts are not public API.
- The upload limit is 20 MiB per file; import batches allow at most 10 files and 64 MiB total.
- Go AI responses are bounded to 8 MiB and AI calls use the request context with a bounded timeout.
- NER is advisory; local DOCX validation determines `validated` status.
- Current NER labels remain `PER`, `ORG`, `LOC`, `MISC`; do not infer domain-specific species/parasite/indicator classes or write entities into business tables.
- Do not calculate embeddings in the import-entity pipeline or add import files to generic RAG sources.
- The internal AI call must not hold an open PostgreSQL transaction.

## Review Focus

- SHA-256 mismatch or invalid `import_file_id`: reject the AI request and return no entities.
- Entity offsets after chunking: report offsets relative to the extracted document text, not the chunk-local text.
- Empty extraction or no recognized entities: return a valid empty-entity result (or a contract error for genuinely empty text) without fabricating entities.
- AI/model unavailable, malformed response, wrong pipeline version, or over-limit response: preserve local validation and report a bounded NER warning; never trust a malformed entity payload.
- Parse failures and `direct_write` mode: do not call NER; preserve existing import error/atomic-write behavior.

---

### Task 1: Add a compact Python import-entity endpoint

**Files:**
- Create: `ai/app/api/import_entities.py`
- Create: `ai/app/pipelines/import_entities.py`
- Modify: `ai/app/domain/contracts.py`
- Modify: `ai/app/main.py`
- Test: `ai/tests/test_import_entities.py`

**Interfaces:**
- Consumes: `extract_text`, `chunk_text`, `local_models.recognize_entities`, current `NEREntity` and the approved design.
- Exact response: `status` (`succeeded` or `partial`), `pipeline_version="import-entity-ner-v1"`, `model`, `ner_model`, `file_name`, `mime_type`, `sha256`, `import_file_id`, `entities` (at most 2048; each has `type`, `value`, `normalized_value`, document-level `start`/`end`), `warnings`, and provenance. Reaching the cap returns `partial` with `entity_limit_reached`.
- Produces: `POST /v1/import-entities` with multipart fields `file`, `import_file_id`, and `sha256`; response shape is above.

- [ ] **Step 1: Write failing contract/route tests** named `test_import_entities_returns_document_offsets_without_embeddings`, `test_import_entities_returns_empty_entity_list`, and `test_import_entities_rejects_hash_mismatch`. Stub only the model boundary; assert document-level offsets, an empty list when nothing is recognized, hash rejection, and no `embed_texts` call.
- [ ] **Step 2: Run the tests and confirm the expected missing-route/contract failures.** Run: `cd ai && pytest tests/test_import_entities.py -q`.
- [ ] **Step 3: Implement the Pydantic response/entity contract, extraction-only pipeline, route and router registration.** Reuse the current text extraction/chunking and NER sanitization; enforce upload bounds, DOCX/hash contract, provenance and a bounded entity response.
- [ ] **Step 4: Run the focused AI tests and confirm success.** Run: `cd ai && pytest tests/test_import_entities.py tests/test_document_processing.py -q`.
- [ ] **Step 5: Commit this working Python slice** with the eval `commit` namespace.

### Task 2: Add a typed Go client for the internal endpoint

**Files:**
- Create: `backend/internal/httpapi/import_ner.go`
- Create: `backend/internal/httpapi/import_ner_test.go`
- Reuse: `backend/internal/httpapi/ai_gateway.go`

**Interfaces:**
- Consumes: `(*server).aiCall`, request correlation ID, the uploaded content, file ID, file name, MIME type and SHA-256.
- Produces: `(*server).extractImportEntities(r, fileID, fileName, content, sha256) (ImportEntityResult, error)` with typed validation of status, pipeline version, model, hash, and entity spans. Build a multipart request and pass it to `aiCall`; map malformed success payloads to the existing safe AI error type.

- [ ] **Step 1: Write failing transport tests** named `TestExtractImportEntitiesSendsBoundedMultipartRequest` and `TestExtractImportEntitiesRejectsInvalidResponse`. Use `httptest.Server`; assert multipart metadata/file bytes and reject bad status/version/hash/offsets.
- [ ] **Step 2: Run those tests and confirm expected failures.** Run: `cd backend && go test ./internal/httpapi -run 'TestExtractImportEntities' -count=1`.
- [ ] **Step 3: Implement the typed request/response and transport helper.** Keep response handling bounded by `aiCall`; do not log document contents or expose upstream bodies.
- [ ] **Step 4: Run the focused Go tests and confirm success.** Run: `cd backend && go test ./internal/httpapi -run 'TestExtractImportEntities' -count=1`.
- [ ] **Step 5: Commit this working Go transport slice** with the eval `commit` namespace.

### Task 3: Integrate NER into validated import reports

**Files:**
- Modify: `backend/internal/httpapi/operations.go` (`createImport`)
- Create or modify: `backend/internal/integration/import_validation_test.go`
- Modify: `docs/PROJECT.md` (import/AI behavior and route map if needed)

**Interfaces:**
- Consumes: `extractImportEntities` from Task 2 and the current processing/validated import-file store methods.
- Produces: successful `validate_only` and `direct_write` reports with `entity_extraction` containing validated entities and model/pipeline provenance; on NER failure, preserve local validation/write behavior and add a safe warning. Local parse failures do not invoke NER.

- [ ] **Step 1: Write a failing PostgreSQL integration test** named `TestImportReportsIncludeNER`; use the existing import harness and a fake internal AI server. Assert both modes send the persisted file ID, hash, filename and bytes and return entity data; add subcases for AI unavailability (local validation/write behavior remains unchanged) and invalid local parse (NER is not called).
- [ ] **Step 2: Run the integration tests and confirm they fail for the missing call/result.** Run: `cd backend && VNIRO_INTEGRATION=1 go test ./internal/integration -run 'TestImportReportsIncludeNER' -count=1` against a disposable pgvector PostgreSQL database.
- [ ] **Step 3: Refactor import finalization so no DB transaction spans parsing or NER.** Persist the processing row in a short transaction, parse and call NER outside a transaction, then use a short transaction for the final report/status and (for `direct_write`) the business writes. Local rules remain authoritative; AI failures only add warnings. On parse/write failure, store the existing error report and error row without leaving partial domain writes.
- [ ] **Step 4: Run the focused integration test and existing import package tests.** Run: `cd backend && VNIRO_INTEGRATION=1 go test ./internal/integration -run 'TestImportReportsIncludeNER|TestImportReportsRejectedFiles' -count=1` and `cd backend && go test ./internal/httpapi -run 'TestImport|TestExtractImportEntities' -count=1`.
- [ ] **Step 5: Update `docs/PROJECT.md`** to describe advisory NER in import reports for both modes and the private endpoint boundary; do not document the internal endpoint as public API.
- [ ] **Step 6: Commit the end-to-end import integration and documentation** with the eval `commit` namespace.

### Task 4: Run final focused Go and AI verification

**Files:**
- Verify only: `ai/tests/test_import_entities.py`, `ai/tests/test_document_processing.py`, Go HTTP API and import integration tests.

- [ ] **Step 1: Run the AI tests.** `cd ai && pytest tests/test_import_entities.py tests/test_document_processing.py -q` — all pass.
- [ ] **Step 2: Run the Go HTTP API tests.** `cd backend && go test ./internal/httpapi` — all pass.
- [ ] **Step 3: Run the disposable-PostgreSQL import integration tests.** `cd backend && VNIRO_INTEGRATION=1 go test ./internal/integration -run 'TestValidateOnlyImportIncludesNER|TestImportReportsRejectedFiles' -count=1` — all pass.
- [ ] **Step 4: Run static checks:** `cd ai && python -m compileall -q app tests`; `cd backend && gofmt -d internal/httpapi/import_ner.go internal/httpapi/import_ner_test.go internal/httpapi/operations.go internal/integration/import_validation_test.go`; `cd backend && go vet ./internal/httpapi ./internal/integration`. All commands exit successfully.
- [ ] **Step 5: Run `ohmygo gate --json --cwd .`** and report its result honestly, including any known unrelated baseline findings; review the final diff before concluding.
