# GigaChat Provider Implementation Plan

> **For agentic workers:** Follow the approved user request and test-driven development. Keep credentials out of tracked files, logs, responses, and test fixtures.

**Goal:** Configure the AI service to use GigaChat chat completions with OAuth access-token caching, leaving the authorization key blank for the user to enter locally.

**Architecture:** Preserve the existing OpenAI-compatible provider path for other deployments and add a `gigachat` provider that exchanges the configured Authorization Key for a short-lived access token, caches it under a lock until shortly before expiry, and sends the existing chat-completion payload to GigaChat. Compose passes provider settings to the AI container; `.env.example` documents the variables and the local `.env` receives placeholders without being read or printing its existing contents.

**Tech Stack:** Python 3.12, `urllib`, FastAPI, Docker Compose, pytest.

**Spec:** Official GigaChat authorization and chat API documentation plus the user-approved request in the current conversation. Official docs: https://developers.sber.ru/docs/ru/gigachat/api/authorization, https://developers.sber.ru/docs/ru/gigachat/api/reference/rest/post-token, https://developers.sber.ru/docs/ru/gigachat/api/reference/rest/post-chat.

## Global Constraints

- Never read, print, commit, or log `.env` credentials; only append non-secret provider configuration and leave `GIGACHAT_AUTH_KEY` empty.
- Do not make a live GigaChat/provider request; tests must mock both OAuth and chat HTTP calls.
- Treat the Authorization Key as the Basic credential supplied by GigaChat; it is not an access token and must not be re-encoded.
- Cache access tokens until 60 seconds before `expires_at`; never expose provider errors or token contents to clients.
- Keep existing OpenAI-compatible configuration available when `LLM_PROVIDER` is not `gigachat`.

## Review Focus

- Missing auth key must fail locally without network access; test no request is made.
- OAuth token failure/malformed response must not leak response bodies or credentials; test sanitized errors.
- Concurrent calls must not stampede token creation; test token-cache reuse.
- Expired/near-expiry tokens must be refreshed; test both sides of the refresh threshold.
- Existing provider behavior and local model operations must remain unchanged; run current provider/local AI tests.

---

### Task 1: GigaChat OAuth and provider transport

**Files:**
- Modify: `ai/app/providers/openai_compatible.py` or a focused GigaChat provider module called by it
- Test: `ai/tests/test_ai_service.py`

**Interfaces:**
- Preserve `provider_completion(prompt: str) -> str` for LLM pipelines.
- Add configuration for provider, authorization key, OAuth URL/scope, GigaChat API base URL, and default model `GigaChat-2-Lite`.

- [ ] Add mocked tests for OAuth request headers/body, bearer chat request, token reuse/refresh, missing credential, provider error sanitization, and existing-compatible mode.
- [ ] Implement token exchange using POST `/api/v2/oauth`, `Authorization: Basic <key>`, a fresh `RqUID` UUID, and URL-encoded scope; cache using the returned `expires_at`.
- [ ] Use GigaChat chat endpoint with the existing JSON messages payload and `Authorization: Bearer <access_token>`; retain response-size and timeout limits.
- [ ] Run focused AI provider tests and the local document/embedding tests; confirm every test uses mocked transports.

### Task 2: Runtime configuration

**Files:**
- Modify: `docker-compose.yml`, `.env.example`, and `.env` (append only; never read)

- [ ] Add `LLM_PROVIDER=gigachat`, `GIGACHAT_AUTH_KEY=` (blank), `GIGACHAT_SCOPE=GIGACHAT_API_PERS`, the official OAuth endpoint, GigaChat API URL, and `LLM_MODEL=GigaChat-2-Lite` defaults.
- [ ] Pass variables through Compose only to the AI service; do not put credentials in the backend or frontend containers.
- [ ] Append the same non-secret configuration to the existing `.env` without displaying or reading it.
- [ ] Run Compose config validation without emitting resolved environment values; verify missing key leaves the AI service unconfigured and makes no outbound request.

### Task 3: Commit boundary

- [ ] Commit provider transport/tests separately from Compose/environment defaults after their checks pass.
