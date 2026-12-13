import hashlib
from typing import Any

from fastapi import HTTPException

from ..config import settings
from ..domain.contracts import (
    IMPORT_ENTITY_PIPELINE_VERSION,
    ImportEntityRequest,
    ImportEntityResponse,
    ImportEntitySpan,
)
from ..domain.errors import contract_error
from ..extraction import chunk_text, extract_text
from ..providers import local_models

MAX_IMPORT_ENTITIES = 2048


def metadata(provenance: dict[str, Any]) -> dict[str, Any]:
    ner_model = settings().ner_model
    return {"model": ner_model, "ner_model": ner_model, "provenance": provenance}


def run(data: bytes, request: ImportEntityRequest) -> ImportEntityResponse:
    actual_hash = hashlib.sha256(data).hexdigest()
    provenance: dict[str, Any] = {
        "import_file_id": request.import_file_id,
        "sha256": actual_hash,
        "file_name": request.file_name,
        "mime_type": request.mime_type,
    }

    try:
        if actual_hash != request.sha256.lower():
            raise HTTPException(422, {"code": "content_hash_mismatch", "message": "Document content hash does not match"})

        extracted = extract_text(data, request.file_name, request.mime_type)
        provenance["mime_type"] = extracted.mime_type
        chunks, chunk_warnings = chunk_text(extracted.text)
        provenance["chunk_count"] = len(chunks)

        entities: list[ImportEntitySpan] = []
        seen: set[tuple[str, str, str, int, int]] = set()
        warnings = extracted.warnings + chunk_warnings
        entity_limit_reached = False
        for chunk in chunks:
            chunk_id = f"import_file:{request.import_file_id}:{actual_hash[:16]}:{chunk.number}"
            chunk_entities, entity_warnings = local_models.recognize_entities(chunk.text, chunk_id)
            warnings.extend(entity_warnings)
            for entity in chunk_entities:
                start = chunk.start + entity.start
                end = chunk.start + entity.end
                key = (entity.type, entity.value, entity.normalized_value, start, end)
                if key in seen:
                    continue
                if len(entities) == MAX_IMPORT_ENTITIES:
                    entity_limit_reached = True
                    break
                seen.add(key)
                entities.append(
                    ImportEntitySpan(
                        type=entity.type,
                        value=entity.value,
                        normalized_value=entity.normalized_value,
                        start=start,
                        end=end,
                    )
                )
            if entity_limit_reached:
                break

        if entity_limit_reached:
            warnings.append("entity_limit_reached")
        status = "partial" if entity_limit_reached or "chunk_limit_reached" in warnings else "succeeded"
        provenance["entity_count"] = len(entities)
        return ImportEntityResponse(
            status=status,
            file_name=request.file_name,
            mime_type=extracted.mime_type,
            sha256=actual_hash,
            import_file_id=request.import_file_id,
            entities=entities,
            warnings=list(dict.fromkeys(warnings)),
            **metadata(provenance),
        )
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else {}
        contract_error(
            error.status_code,
            detail.get("code", "import_entity_processing_failed"),
            detail.get("message", "Import entity extraction failed"),
            IMPORT_ENTITY_PIPELINE_VERSION,
            metadata=metadata(provenance),
        )
