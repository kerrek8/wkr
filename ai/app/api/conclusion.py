from typing import Any

from fastapi import APIRouter

from ..domain.contracts import ConclusionDraftRequest
from ..pipelines.conclusion import run

router = APIRouter()


@router.post("/v1/conclusion-draft")
def conclusion_draft(request: ConclusionDraftRequest) -> dict[str, Any]:
    return run(request)
