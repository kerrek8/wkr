from typing import Any

from fastapi import APIRouter

from ..domain.contracts import RAGSearchRequest
from ..pipelines.rag import run

router = APIRouter()


@router.post("/v1/rag-search")
def rag_search(request: RAGSearchRequest) -> dict[str, Any]:
    return run(request)
