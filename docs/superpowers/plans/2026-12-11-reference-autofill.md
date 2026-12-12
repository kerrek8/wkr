# Import Reference Auto-Population Implementation Plan

> **For agentic workers:** Follow the approved user design and use test-driven development. Execute this plan in small logical blocks; do not commit unrelated pre-existing edits.

**Goal:** Add unknown, explicitly recognized DOCX reference values automatically as inactive dictionary rows, link imported records to those rows, and let every authenticated user edit reference fields.

**Architecture:** Extend the current typed DOCX import mapping rather than guessing entities from prose or invoking an LLM. In `direct_write`, exact-match existing rows first, then create deterministic inactive references in the same transaction as the card/sample; use explicit neutral metadata for required columns, including a dedicated unassigned basin/district for water bodies. All logged-in users may view and edit reference fields; create, deactivate, and activation remain admin-only. Preserve source/created-reference details in the per-file import result and audit edits.

**Tech Stack:** Go 1.27, chi, pgx/sqlc, PostgreSQL, React/TypeScript.

**Spec:** User-approved design in the current conversation (inactive auto-created rows; labeled/profile-mapped fields only; all users may edit; GigaChat is a separate plan).

## Global Constraints

- Do not infer reference values from unstructured prose or call an LLM during import.
- `validate_only` must not mutate references or cards.
- Do not assign the first row in a dictionary when a mapped value exists; use its matched/created ID.
- Keep newly generated references inactive until an administrator activates them.
- Preserve the existing admin-only create/deactivate boundary; record all updates in the audit log.
- Do not modify unrelated user changes already present in the worktree.

## Review Focus

- Re-importing the same normalized name must reuse one reference, not create duplicates; test repeated direct import.
- Case/spacing variants must resolve to the same reference; test normalized matching.
- Water-body creation must use the dedicated unassigned basin and district, never an arbitrary existing basin; test its FK and inactive state.
- `validate_only` must leave reference counts unchanged; test against the import endpoint.
- A non-admin authenticated user may edit, but not create/deactivate/activate, a reference; test each permission boundary.

---

### Task 1: Reference-aware direct import

**Files:**
- Modify: `backend/internal/httpapi/operations.go`
- Modify: the SQL source for `CreateImportedCard` and its sqlc-generated Go output
- Test: `backend/internal/httpapi/operations_test.go` and the existing import integration test file

**Interfaces:**
- Consume the current `importProfile` mapping and per-file transaction.
- Produce imported card/sample rows referencing resolved or newly created reference IDs; include created-reference metadata in the file result.

- [ ] Add failing tests for unknown fish species, unknown water body, repeated import reuse, and `validate_only` non-mutation.
- [ ] Implement case/space-normalized lookup and deterministic `imp-<hash>` codes; create inactive rows transactionally. For required fields without source data, use explicit unverified defaults (`Не определена`; reserved `Не указан` basin/district; indicator category `Импорт`, unit `Без единицы`, and type inferred from value when possible).
- [ ] Extend recognized mappings to the dictionary-backed fields supported by this importer; do not infer unlabelled text. Keep imports that lack required card values on existing behavior unless a mapped value is present.
- [ ] Update the card insert query to receive explicit research-type and water-body IDs instead of selecting the first dictionary row when mapped values exist. Regenerate sqlc output through the repository's existing generator.
- [ ] Run focused import unit/integration tests; verify unknown references are linked and inactive, repeated imports reuse them, and `validate_only` does not create them.

### Task 2: Shared reference editing with admin safeguards

**Files:**
- Modify: `backend/internal/httpapi/reference_admin.go`, `backend/internal/httpapi/server.go`
- Modify: `frontend/src/ReferenceAdmin.tsx`, `frontend/src/main.tsx`
- Test: `backend/internal/httpapi/http_test.go` or the narrow existing reference integration tests

**Interfaces:**
- All authenticated roles may list reference definitions/items and PATCH reference fields.
- Admin-only create, deactivate, and `is_active` changes remain restricted.

- [ ] Add failing role tests: researcher can list/edit; unauthenticated gets 401; researcher cannot create, deactivate, or activate.
- [ ] Update API role checks and type validation for shared edits; retain allowlisted table/field SQL identifiers and audit attribution.
- [ ] Expose the reference editor to all roles; hide create/deactivate/activation controls from non-admins while retaining row editing.
- [ ] Run focused Go tests and `cd frontend && bun run check`.

### Task 3: Roadmap state

**Files:**
- Modify: `docs/ROADMAP.md`

- [ ] After all behavior and tests pass, mark the existing recognition/matching roadmap milestone complete only if the delivered field coverage and import review behavior satisfy it; otherwise leave the item open and note the exact remaining scope.

## Commit boundaries

- Commit the reference-aware import block after its focused tests pass.
- Commit shared reference editing separately after its role tests and frontend check pass.
