import math
import os
import threading
from functools import lru_cache
from numbers import Integral, Real
from typing import Any

from fastapi import HTTPException
from pydantic import ValidationError

from ..config import settings
from ..domain.contracts import EMBEDDING_DIMENSIONS, NEREntity
from ..domain.errors import error_detail
from ..extraction import normalize_text

_model_lock = threading.RLock()


def _failure(code: str, message: str, status: int = 503) -> HTTPException:
    return HTTPException(status, error_detail(code, message))


@lru_cache(maxsize=1)
def _load_ner(model_name: str, device: str) -> Any:
    from transformers import pipeline

    return pipeline("token-classification", model=model_name, tokenizer=model_name, aggregation_strategy="simple", stride=32, device=device)


@lru_cache(maxsize=1)
def _load_embedding(model_name: str, device: str) -> Any:
    from sentence_transformers import SentenceTransformer

    return SentenceTransformer(model_name, device=device)


def _check_dimensions_config() -> None:
    if os.getenv("EMBEDDING_DIMENSIONS", str(EMBEDDING_DIMENSIONS)).strip() != str(EMBEDDING_DIMENSIONS):
        raise _failure("embedding_dimension_mismatch", "Embedding dimension must be 384")


def validate_embeddings(value: Any, expected_count: int) -> list[list[float]]:
    if hasattr(value, "tolist"):
        value = value.tolist()
    if not isinstance(value, list) or len(value) != expected_count:
        raise _failure("local_model_invalid_response", "Local model returned an invalid embedding batch", 502)
    result: list[list[float]] = []
    for vector in value:
        if not isinstance(vector, list):
            raise _failure("local_model_invalid_response", "Local model returned an invalid embedding", 502)
        if len(vector) != EMBEDDING_DIMENSIONS:
            raise _failure("embedding_dimension_mismatch", "Local model embedding dimension must be 384", 502)
        clean: list[float] = []
        for number in vector:
            try:
                finite = isinstance(number, Real) and not isinstance(number, bool) and math.isfinite(number)
            except OverflowError:
                finite = False
            if not finite:
                raise _failure("local_model_invalid_response", "Local model returned a non-finite embedding", 502)
            clean.append(float(number))
        if not any(clean):
            raise _failure("local_model_invalid_response", "Local model returned a zero embedding", 502)
        result.append(clean)
    return result


def embed_texts(texts: list[str]) -> list[list[float]]:
    config = settings()
    _check_dimensions_config()
    if not texts or len(texts) > config.max_chunks or any(not text.strip() for text in texts):
        raise _failure("invalid_embedding_input", "Embedding input is empty or exceeds the chunk limit", 422)
    if sum(len(text.encode("utf-8")) for text in texts) > config.max_text_bytes + config.max_chunks * 320:
        raise _failure("invalid_embedding_input", "Embedding input exceeds the text limit", 413)
    try:
        with _model_lock:
            model = _load_embedding(config.embedding_model, config.device)
            vectors = model.encode(texts, batch_size=8, show_progress_bar=False, convert_to_numpy=True, normalize_embeddings=True)
    except (ImportError, OSError, RuntimeError, ValueError, TypeError) as error:
        raise _failure("local_model_unavailable", "Local embedding model is unavailable") from error
    return validate_embeddings(vectors, len(texts))


def sanitize_entities(value: Any, text: str, chunk_id: str) -> tuple[list[NEREntity], list[str]]:
    if not isinstance(value, list) or len(value) > 2048:
        raise _failure("local_model_invalid_response", "Local model returned invalid entities", 502)
    entities: list[NEREntity] = []
    dropped = False
    seen: set[tuple[str, int, int]] = set()
    for item in value:
        if not isinstance(item, dict):
            dropped = True
            continue
        entity_type = item.get("entity_group")
        start, end = item.get("start"), item.get("end")
        if (not isinstance(entity_type, str) or entity_type not in {"PER", "ORG", "LOC", "MISC"}
                or not isinstance(start, Integral) or isinstance(start, bool)
                or not isinstance(end, Integral) or isinstance(end, bool)
                or not 0 <= start < end <= len(text)):
            dropped = True
            continue
        if "score" in item:
            score = item["score"]
            if not isinstance(score, Real) or isinstance(score, bool) or not 0 <= score <= 1:
                dropped = True
                continue
        key = (entity_type, int(start), int(end))
        if key in seen:
            continue
        source_value = text[start:end]
        try:
            entity = NEREntity(type=entity_type, value=source_value, normalized_value=normalize_text(source_value).casefold(), chunk_id=chunk_id, start=int(start), end=int(end))
        except ValidationError:
            dropped = True
            continue
        seen.add(key)
        entities.append(entity)
    return entities, ["invalid_entities_discarded"] if dropped else []


def recognize_entities(text: str, chunk_id: str) -> tuple[list[NEREntity], list[str]]:
    if not text or len(text) > 600:
        raise _failure("invalid_ner_input", "NER input exceeds the chunk limit", 422)
    config = settings()
    try:
        with _model_lock:
            model = _load_ner(config.ner_model, config.device)
            result = model(text)
    except (ImportError, OSError, RuntimeError, ValueError, TypeError) as error:
        raise _failure("local_model_unavailable", "Local entity model is unavailable") from error
    return sanitize_entities(result, text, chunk_id)
