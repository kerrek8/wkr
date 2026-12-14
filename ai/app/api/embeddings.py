from fastapi import APIRouter, HTTPException

from ..config import settings
from ..domain.contracts import (
    EMBEDDING_PIPELINE_VERSION,
    EmbeddingBatchRequest,
    EmbeddingBatchResponse,
    EmbeddingRequest,
    EmbeddingResponse,
)
from ..domain.errors import contract_error
from ..domain.provenance import source_references
from ..providers import local_models

router = APIRouter()


@router.post("/v1/embeddings", response_model=EmbeddingResponse)
def embeddings(request: EmbeddingRequest) -> EmbeddingResponse:
    config = settings()
    sources = source_references([request.source] if request.source else [])
    provenance = {"sources": sources}
    try:
        vector = local_models.embed_texts([request.text])[0]
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else {}
        contract_error(error.status_code, detail.get("code", "local_model_unavailable"), detail.get("message", "Local embedding model is unavailable"), EMBEDDING_PIPELINE_VERSION, metadata={"model": config.embedding_model, "embedding_model": config.embedding_model, "dimensions": 384, "provenance": provenance})
    return EmbeddingResponse(model=config.embedding_model, embedding=vector, sources=sources, provenance=provenance)


@router.post("/v1/embeddings/batch", response_model=EmbeddingBatchResponse)
def batch_embeddings(request: EmbeddingBatchRequest) -> EmbeddingBatchResponse:
    config = settings()
    try:
        vectors = local_models.embed_texts(request.texts)
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else {}
        contract_error(error.status_code, detail.get("code", "local_model_unavailable"), detail.get("message", "Local embedding model is unavailable"), EMBEDDING_PIPELINE_VERSION, metadata={"model": config.embedding_model, "embedding_model": config.embedding_model, "dimensions": 384})
    return EmbeddingBatchResponse(model=config.embedding_model, embeddings=vectors)
