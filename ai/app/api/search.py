from typing import Any

from fastapi import APIRouter

from ..domain.contracts import NLSearchRequest
from ..pipelines.nl_search import run

router = APIRouter()


@router.post("/v1/nl-search")
def natural_language_search(request: NLSearchRequest) -> dict[str, Any]:
    return run(request)
