import os
from typing import Any, Callable

from fastapi import HTTPException

from ..domain.contracts import CONCLUSION_PIPELINE_VERSION, ConclusionDraftRequest
from ..domain.errors import contract_error, error_detail
from ..domain.provenance import source_references
from ..providers import openai_compatible


def run(request: ConclusionDraftRequest, completion: Callable[[str], str] | None = None) -> dict[str, Any]:
    if completion is None:
        completion = openai_compatible.provider_completion
    prompt_version = CONCLUSION_PIPELINE_VERSION
    sources = source_references(request.context.get("sources"))
    prompt = (
        "Сформируй черновик заключения по карточке НИР. "
        "Не выдумывай нормативные выводы; используй только переданные источники. "
        "Нормативные выводы допустимы только для источников с approved=true; иначе явно укажи "
        "отсутствие утвержденного источника. Верни только текст заключения. "
        f"Идентификатор карточки: {request.research_card_id}. Контекст: {request.context}"
    )
    try:
        draft = completion(prompt).strip()
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else error_detail("provider_error", str(error.detail))
        contract_error(error.status_code, detail.get("code", "provider_error"), detail.get("message", "AI provider error"), CONCLUSION_PIPELINE_VERSION, prompt_version)
    return {
        "status": "succeeded",
        "prompt_version": prompt_version,
        "pipeline_version": CONCLUSION_PIPELINE_VERSION,
        "model": os.getenv("LLM_MODEL", "default"),
        "draft": draft,
        "sources": sources,
        "provenance": {"research_card_id": request.research_card_id, "sources": sources},
        "warnings": [] if sources else ["no_verified_sources"],
    }
