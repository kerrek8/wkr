import os
from typing import Any, NoReturn

from fastapi import HTTPException, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse

from ..config import settings
from .contracts import (
    CONCLUSION_PIPELINE_VERSION,
    DOCUMENT_PIPELINE_VERSION,
    IMPORT_ENTITY_PIPELINE_VERSION,
    EMBEDDING_PIPELINE_VERSION,
    NL_SEARCH_PIPELINE_VERSION,
    RAG_PIPELINE_VERSION,
)


def error_detail(code: str, message: str) -> dict[str, str]:
    return {"code": code, "message": message}


def contract_error(
    status_code: int,
    code: str,
    message: str,
    pipeline_version: str,
    prompt_version: str | None = None,
    *,
    metadata: dict[str, Any] | None = None,
) -> NoReturn:
    detail: dict[str, Any] = {
        "status": "unavailable" if status_code == 503 else "failed",
        "pipeline_version": pipeline_version,
        "sources": [],
        "model": os.getenv("LLM_MODEL", "default"),
        "provenance": {},
        "error": error_detail(code, message),
    }
    if prompt_version:
        detail["prompt_version"] = prompt_version
    if metadata:
        detail.update(metadata)
    raise HTTPException(status_code=status_code, detail=detail)


async def validation_error(request: Request, error: RequestValidationError) -> JSONResponse:
    versions = {
        "/v1/conclusion-draft": CONCLUSION_PIPELINE_VERSION,
        "/v1/nl-search": NL_SEARCH_PIPELINE_VERSION,
        "/v1/embeddings": EMBEDDING_PIPELINE_VERSION,
        "/v1/document-process": DOCUMENT_PIPELINE_VERSION,
        "/v1/import-entities": IMPORT_ENTITY_PIPELINE_VERSION,
        "/v1/rag-search": RAG_PIPELINE_VERSION,
    }
    version = versions.get(request.url.path)
    detail: dict[str, Any] = {
        "status": "failed",
        "pipeline_version": version,
        "model": os.getenv("LLM_MODEL", "default"),
        "sources": [],
        "provenance": {},
        "error": error_detail("invalid_request", "AI request does not match the operation contract"),
    }
    config = settings()
    if version == EMBEDDING_PIPELINE_VERSION:
        detail.update(model=config.embedding_model, embedding_model=config.embedding_model, dimensions=384)
    elif version == DOCUMENT_PIPELINE_VERSION:
        detail.update(model=config.ner_model, ner_model=config.ner_model, embedding_model=config.embedding_model, dimensions=384)
    elif version == IMPORT_ENTITY_PIPELINE_VERSION:
        detail.update(model=config.ner_model, ner_model=config.ner_model)
    if version == CONCLUSION_PIPELINE_VERSION:
        detail["prompt_version"] = version
    return JSONResponse(status_code=422, content={"detail": detail})
