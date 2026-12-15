import json
import urllib.error
import uuid

import pytest
from fastapi import HTTPException
from fastapi.testclient import TestClient

from app.domain.contracts import ConclusionDraftRequest, NLSearchRequest, RAGSearchRequest, RAGSource
from app.domain.provenance import source_references
from app.main import app
from app.pipelines import conclusion, nl_search, rag
from app.providers import local_models, openai_compatible as provider


client = TestClient(app)


def test_health_and_readiness():
    assert client.get("/healthz").json() == {"status": "ok"}
    assert client.get("/readyz").json() == {"status": "ready"}


def test_provider_not_configured(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "openai_compatible")
    monkeypatch.delenv("LLM_BASE_URL", raising=False)
    monkeypatch.delenv("LLM_API_KEY", raising=False)
    monkeypatch.delenv("GIGACHAT_AUTH_KEY", raising=False)
    with pytest.raises(HTTPException) as raised:
        provider.provider_completion("hello")
    assert raised.value.status_code == 503
    assert raised.value.detail["code"] == "provider_not_configured"

def test_gigachat_oauth_and_cached_token(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "gigachat")
    monkeypatch.setenv("LLM_BASE_URL", "")
    monkeypatch.setenv("LLM_API_KEY", "")
    monkeypatch.setenv("GIGACHAT_AUTH_KEY", "already-base64-authorization-key")
    monkeypatch.setenv("GIGACHAT_OAUTH_URL", "https://oauth.example/token")
    monkeypatch.setenv("GIGACHAT_API_URL", "https://api.example")
    monkeypatch.setenv("GIGACHAT_SCOPE", "GIGACHAT_API_PERS")
    monkeypatch.setenv("GIGACHAT_VERIFY_SSL", "true")
    monkeypatch.setenv("LLM_MODEL", "GigaChat-2")
    responses = [
        {"access_token": "short-lived-token", "expires_at": 4102444800000},
        {"choices": [{"message": {"content": "first"}}]},
        {"choices": [{"message": {"content": "second"}}]},
    ]
    requests = []

    class Response:
        def __init__(self, value):
            self.value = value

        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self, size):
            return json.dumps(self.value).encode()

    def fake_urlopen(request, timeout):
        requests.append(request)
        return Response(responses.pop(0))

    monkeypatch.setattr(provider.urllib.request, "urlopen", fake_urlopen)
    assert provider.provider_completion("hello") == "first"
    assert provider.provider_completion("again") == "second"
    assert len(requests) == 3
    oauth_request, first_chat, second_chat = requests
    assert oauth_request.full_url == "https://oauth.example/token"
    assert oauth_request.get_header("Authorization") == "Basic already-base64-authorization-key"
    assert oauth_request.get_header("Content-type") == "application/x-www-form-urlencoded"
    assert b"scope=GIGACHAT_API_PERS" in oauth_request.data
    assert uuid.UUID(oauth_request.get_header("Rquid")).version == 4
    assert first_chat.full_url == "https://api.example/v1/chat/completions"
    assert first_chat.get_header("Authorization") == "Bearer short-lived-token"
    assert json.loads(first_chat.data)["model"] == "GigaChat-2"
    assert second_chat.get_header("Authorization") == "Bearer short-lived-token"


def test_gigachat_default_model_uses_available_model(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "gigachat")
    monkeypatch.setenv("LLM_MODEL", "default")
    requests = []

    def fake_provider_json(path, payload):
        requests.append((path, payload))
        return {"choices": [{"message": {"content": "ok"}}]}

    monkeypatch.setattr(provider, "provider_json", fake_provider_json)
    assert provider.effective_model_name() == "GigaChat-3-Ultra"
    assert provider.provider_completion("hello") == "ok"
    assert requests[0][0] == "chat/completions"
    assert requests[0][1]["model"] == "GigaChat-3-Ultra"


def test_gigachat_tls_verification_can_be_disabled(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "gigachat")
    monkeypatch.setenv("GIGACHAT_AUTH_KEY", "test-key")
    monkeypatch.setenv("GIGACHAT_OAUTH_URL", "https://oauth.example/token")
    monkeypatch.setenv("GIGACHAT_API_URL", "https://api.example")
    monkeypatch.setenv("GIGACHAT_VERIFY_SSL", "false")
    monkeypatch.setattr(provider, "_gigachat_cached_config", None)
    monkeypatch.setattr(provider, "_gigachat_cached_token", "")
    monkeypatch.setattr(provider, "_gigachat_cached_expires_at", 0.0)
    responses = [
        {"access_token": "token", "expires_at": 4102444800000},
        {"choices": [{"message": {"content": "ok"}}]},
    ]
    contexts = []

    class Response:
        def __init__(self, value):
            self.value = value

        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self, size):
            return json.dumps(self.value).encode()

    def fake_urlopen(request, timeout, **kwargs):
        contexts.append(kwargs.get("context"))
        return Response(responses.pop(0))

    monkeypatch.setattr(provider.urllib.request, "urlopen", fake_urlopen)
    assert provider.provider_completion("hello") == "ok"
    assert len(contexts) == 2
    assert all(context is not None for context in contexts)
    assert all(context.verify_mode == 0 and not context.check_hostname for context in contexts)



def test_provider_unavailable_timeout_and_invalid_json(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "openai_compatible")
    monkeypatch.setenv("LLM_BASE_URL", "https://llm.example")
    monkeypatch.setenv("LLM_API_KEY", "secret")

    def unavailable(*args, **kwargs):
        raise urllib.error.URLError("offline")

    monkeypatch.setattr(provider.urllib.request, "urlopen", unavailable)
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.detail["code"] == "provider_unavailable"

    monkeypatch.setattr(provider.urllib.request, "urlopen", lambda *args, **kwargs: (_ for _ in ()).throw(TimeoutError()))
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.detail["code"] == "provider_unavailable"

    class Response:
        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self, size):
            return b"not-json"

    monkeypatch.setattr(provider.urllib.request, "urlopen", lambda *args, **kwargs: Response())
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.status_code == 502
    assert raised.value.detail["code"] == "provider_invalid_response"


def test_provider_rejects_oversized_response(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "openai_compatible")
    monkeypatch.setenv("LLM_BASE_URL", "https://llm.example")
    monkeypatch.setenv("LLM_API_KEY", "secret")

    class Response:
        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self, size):
            return b"x" * (provider.MAX_PROVIDER_RESPONSE_BYTES + 1)

    monkeypatch.setattr(provider.urllib.request, "urlopen", lambda *args, **kwargs: Response())
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.detail["message"] == "AI provider response is too large"


def test_provider_completion_validation(monkeypatch):
    monkeypatch.setattr(provider, "provider_json", lambda path, payload: {"choices": []})
    with pytest.raises(HTTPException) as raised:
        provider.provider_completion("hello")
    assert raised.value.detail["code"] == "provider_invalid_response"



def test_embedding_batch_uses_local_batch(monkeypatch):
    vectors = [[1.0] + [0.0] * 383, [0.0, 1.0] + [0.0] * 382]
    received = []

    def embed_texts(texts):
        received.append(texts)
        return vectors

    monkeypatch.setenv("EMBEDDING_MODEL", "local/test-embedding")
    monkeypatch.setattr(local_models, "embed_texts", embed_texts)
    response = client.post("/v1/embeddings/batch", json={"texts": ["first chunk", "second chunk"]})
    assert response.status_code == 200
    assert response.json()["model"] == "local/test-embedding"
    assert response.json()["embeddings"] == vectors
    assert received == [["first chunk", "second chunk"]]
    assert client.post("/v1/embeddings/batch", json={"texts": []}).status_code == 422


def test_source_sanitization():
    assert source_references(
        [{"source_id": 12, "title": "Report", "secret": "drop"}, {"text": "not a source"}, "bad"]
    ) == [{"id": "12", "title": "Report"}]


def test_date_status_validation_and_deterministic_fallback():
    completion = lambda prompt: json.dumps({"status": "not_allowed", "sql": "drop"})
    result = nl_search.run(NLSearchRequest(query="approved reports"), completion)
    assert result["fallback"] is True
    assert result["filters"] == {"status": "approved"}

    result = nl_search.run(NLSearchRequest(query="approved 2025-01-01 2025-02-01"), lambda prompt: json.dumps({"status": "approved", "date_from": "2025-01-01", "date_to": "2025-02-01"}))
    assert result["status"] == "succeeded"
    assert result["filters"]["status"] == "approved"


def test_conclusion_success_and_provider_failure():
    request = ConclusionDraftRequest(research_card_id=7, context={"sources": [{"id": "doc-1", "title": "Source"}]})
    result = conclusion.run(request, lambda prompt: " Draft text ")
    assert result["draft"] == "Draft text"
    assert result["warnings"] == []

    def fail(prompt):
        raise HTTPException(status_code=503, detail={"code": "provider_unavailable", "message": "offline"})

    with pytest.raises(HTTPException) as raised:
        conclusion.run(request, fail)
    assert raised.value.detail["status"] == "unavailable"
    assert raised.value.detail["prompt_version"] == "conclusion-draft-v2"


def test_rag_source_validation_and_top_k():
    sources = [RAGSource(id="one", text="first"), RAGSource(id="two", text="second")]
    result = rag.run(RAGSearchRequest(query="what", sources=sources, top_k=1), lambda prompt: '{"answer":"found","source_ids":["two"]}')
    assert result["sources"] == [{"id": "two", "text": "second"}]

    with pytest.raises(HTTPException) as raised:
        rag.run(RAGSearchRequest(query="what", sources=sources), lambda prompt: '{"answer":"found","source_ids":[3]}')
    assert raised.value.detail["error"]["code"] == "provider_invalid_response"


def test_embedding_endpoint_rejects_bad_local_model(monkeypatch):
    monkeypatch.setattr(local_models, "embed_texts", lambda texts: (_ for _ in ()).throw(HTTPException(status_code=502, detail={"code": "local_model_invalid_response", "message": "bad"})))
    response = client.post("/v1/embeddings", json={"text": "hello"})
    assert response.status_code == 502
    assert response.json()["detail"]["pipeline_version"] == "embedding-v1"


def test_provider_sanitizes_http_errors_and_non_object_json(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "openai_compatible")
    monkeypatch.setenv("LLM_BASE_URL", "https://llm.example")
    monkeypatch.setenv("LLM_API_KEY", "secret")

    def http_error(*args, **kwargs):
        raise urllib.error.HTTPError("https://llm.example", 500, "secret body", {}, None)

    monkeypatch.setattr(provider.urllib.request, "urlopen", http_error)
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.status_code == 503
    assert raised.value.detail == {"code": "provider_unavailable", "message": "AI provider returned an error"}

    class Response:
        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self, size):
            return b"[]"

    monkeypatch.setattr(provider.urllib.request, "urlopen", lambda *args, **kwargs: Response())
    with pytest.raises(HTTPException) as raised:
        provider.provider_json("chat/completions", {})
    assert raised.value.detail["code"] == "provider_invalid_response"


def test_provider_rejects_empty_completion(monkeypatch):
    monkeypatch.setattr(provider, "provider_json", lambda path, payload: {"choices": [{"message": {"content": " "}}]})
    with pytest.raises(HTTPException) as raised:
        provider.provider_completion("hello")
    assert raised.value.detail["code"] == "provider_invalid_response"



def test_filter_validation_removes_reversed_dates_and_clamps_query():
    result = nl_search.run(
        NLSearchRequest(query="plain query"),
        lambda prompt: json.dumps({"q": "  " + ("x" * 600), "date_from": "2025-03-01", "date_to": "2025-02-01"}),
    )
    assert result["status"] == "succeeded"
    assert len(result["filters"]["q"]) == 500
    assert "date_from" not in result["filters"]
    assert "date_to" not in result["filters"]


def test_http_routes_preserve_success_contracts(monkeypatch):
    monkeypatch.setattr("app.api.conclusion.run", lambda request: {"status": "succeeded", "draft": "ok", "sources": []})
    conclusion_response = client.post("/v1/conclusion-draft", json={"research_card_id": 1})
    assert conclusion_response.status_code == 200
    assert conclusion_response.json()["draft"] == "ok"

    monkeypatch.setattr(
        "app.api.search.run",
        lambda request: {"status": "succeeded", "pipeline_version": "nl-search-v2", "filters": {"status": "approved"}, "fallback": False, "warnings": []},
    )
    search_response = client.post("/v1/nl-search", json={"query": "approved"})
    assert search_response.status_code == 200
    assert search_response.json()["filters"] == {"status": "approved"}

    monkeypatch.setattr(
        "app.api.rag.run",
        lambda request: {"status": "succeeded", "pipeline_version": "rag-v2", "answer": "found", "sources": [], "warnings": ["no_verified_sources"]},
    )
    rag_response = client.post("/v1/rag-search", json={"query": "what", "sources": [{"id": "one", "text": "first"}]})
    assert rag_response.status_code == 200
    assert rag_response.json()["answer"] == "found"


def test_http_validation_rejects_invalid_requests():
    assert client.post("/v1/conclusion-draft", json={"research_card_id": 0}).status_code == 422
    assert client.post("/v1/nl-search", json={"query": ""}).status_code == 422
    assert client.post("/v1/embeddings", json={"text": ""}).status_code == 422
    assert client.post("/v1/rag-search", json={"query": "", "sources": []}).status_code == 422
