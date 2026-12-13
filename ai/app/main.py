from fastapi import FastAPI
from fastapi.exceptions import RequestValidationError

from .api import conclusion, document, embeddings as embeddings_api, health, import_entities as import_entities_api, rag, search
from .domain import errors

__all__ = ["app"]

app = FastAPI(title="ВНИРО AI service", version="0.3.0")
app.add_exception_handler(RequestValidationError, errors.validation_error)
app.include_router(health.router)
app.include_router(conclusion.router)
app.include_router(search.router)
app.include_router(embeddings_api.router)
app.include_router(document.router)
app.include_router(import_entities_api.router)
app.include_router(rag.router)
