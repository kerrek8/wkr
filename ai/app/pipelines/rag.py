import json
from typing import Any, Callable

from fastapi import HTTPException

from ..domain.contracts import RAG_PIPELINE_VERSION, RAGSearchRequest, RAGSearchResponse
from ..domain.errors import contract_error, error_detail
from ..providers import openai_compatible



def _parse_provider_json(raw: str) -> Any:
    content = raw.strip()
    if content.startswith("```") and content.endswith("```"):
        opening, separator, body = content.partition("\n")
        if separator and opening.strip().lower() in {"```", "```json"}:
            content = body[:-3].strip()
    return json.loads(content)


def run(request: RAGSearchRequest, completion: Callable[[str], str] | None = None) -> dict[str, Any]:
    if not request.sources:
        return RAGSearchResponse(model=openai_compatible.effective_model_name(), answer="", warnings=["no_verified_sources"]).model_dump(exclude_none=True)
    if completion is None:
        completion = openai_compatible.provider_completion
    source_ids = {source.id for source in request.sources}
    source_payload = [{"id": source.id, "title": source.title, "text": source.text} for source in request.sources]
    prompt = (
        "Ответь на запрос только по предоставленным источникам. Верни JSON-объект с полями "
        "answer (строка) и source_ids (массив идентификаторов). Не выдумывай источники или идентификаторы. "
        f"Запрос: {request.query}. Источники: {source_payload}"
    )
    try:
        raw = completion(prompt)
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else error_detail("provider_error", str(error.detail))
        contract_error(error.status_code, detail.get("code", "provider_error"), detail.get("message", "AI provider error"), RAG_PIPELINE_VERSION)
    try:
        result = _parse_provider_json(raw)
    except json.JSONDecodeError:
        contract_error(502, "provider_invalid_response", "RAG provider returned invalid JSON", RAG_PIPELINE_VERSION)
    if not isinstance(result, dict) or set(result) - {"answer", "source_ids"} or not isinstance(result.get("answer"), str) or not result["answer"].strip() or len(result["answer"]) > 100_000:
        contract_error(502, "provider_invalid_response", "RAG provider returned an invalid answer", RAG_PIPELINE_VERSION)
    selected_ids = result.get("source_ids", [])
    if not isinstance(selected_ids, list) or any(not isinstance(value, str) for value in selected_ids):
        contract_error(502, "provider_invalid_response", "RAG provider returned invalid source identifiers", RAG_PIPELINE_VERSION)
    if len(selected_ids) != len(set(selected_ids)):
        contract_error(502, "provider_invalid_response", "RAG provider returned duplicate source identifiers", RAG_PIPELINE_VERSION)
    if any(identifier not in source_ids for identifier in selected_ids):
        contract_error(502, "provider_invalid_response", "RAG provider returned an unauthorized source identifier", RAG_PIPELINE_VERSION)
    selected = [source for source in request.sources if source.id in source_ids and source.id in selected_ids][: request.top_k]
    return RAGSearchResponse(
        model=openai_compatible.effective_model_name(),
        answer=result["answer"] if selected else "",
        sources=selected,
        warnings=[] if selected else ["no_verified_sources"],
        provenance={"source_ids": [source.id for source in selected]},
    ).model_dump(exclude_none=True)
