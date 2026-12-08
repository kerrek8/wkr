import json
import os
from typing import Any, Callable

from fastapi import HTTPException

from ..domain.contracts import ALLOWED_SEARCH_FIELDS, NL_SEARCH_PIPELINE_VERSION, NLSearchRequest
from ..domain.errors import contract_error, error_detail
from ..domain.filters import deterministic_filters, validated_filters
from ..providers import openai_compatible


def run(request: NLSearchRequest, completion: Callable[[str], str] | None = None) -> dict[str, Any]:
    if completion is None:
        completion = openai_compatible.provider_completion
    prompt = (
        "Преобразуй запрос в JSON whitelist-фильтров. Допустимые поля: q, status, date_from, date_to. "
        "Допустимые status: draft, in_review, approved, archived. Верни только JSON-объект без SQL. "
        "Запрос: " + request.query
    )
    try:
        raw = completion(prompt)
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else error_detail("provider_error", str(error.detail))
        contract_error(error.status_code, detail.get("code", "provider_error"), detail.get("message", "AI provider error"), NL_SEARCH_PIPELINE_VERSION)
    try:
        model_filters = json.loads(raw)
    except json.JSONDecodeError:
        model_filters = None
    filters = validated_filters(model_filters)
    fallback = not filters
    if fallback:
        filters = deterministic_filters(request.query)
    return {
        "status": "partial" if fallback else "succeeded",
        "pipeline_version": NL_SEARCH_PIPELINE_VERSION,
        "model": os.getenv("LLM_MODEL", "default"),
        "provenance": {},
        "filters": {key: value for key, value in filters.items() if key in ALLOWED_SEARCH_FIELDS},
        "fallback": fallback,
        "warnings": ["deterministic_fallback"] if fallback else [],
    }
