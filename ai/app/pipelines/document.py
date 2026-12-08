import hashlib
from typing import Any

from fastapi import HTTPException

from ..config import settings
from ..domain.contracts import DOCUMENT_PIPELINE_VERSION, DocumentChunk, DocumentProcessRequest, DocumentProcessResponse
from ..domain.errors import contract_error
from ..extraction import chunk_text, extract_text
from ..providers import local_models


def metadata(provenance: dict[str, Any]) -> dict[str, Any]:
    config = settings()
    return {"model": config.ner_model, "ner_model": config.ner_model, "embedding_model": config.embedding_model, "dimensions": 384, "provenance": provenance}


def run(data: bytes, request: DocumentProcessRequest) -> DocumentProcessResponse:
    actual_hash = hashlib.sha256(data).hexdigest()
    provenance = {"research_card_id": request.research_card_id, "attachment_id": request.attachment_id, "sha256": actual_hash, "file_name": request.file_name, "mime_type": request.mime_type}
    try:
        if actual_hash != request.sha256.lower():
            raise HTTPException(422, {"code": "content_hash_mismatch", "message": "Document content hash does not match"})
        extracted = extract_text(data, request.file_name, request.mime_type)
        provenance["mime_type"] = extracted.mime_type
        text_chunks, chunk_warnings = chunk_text(extracted.text)
        vectors = local_models.embed_texts([chunk.text for chunk in text_chunks])
        chunks: list[DocumentChunk] = []
        warnings = extracted.warnings + chunk_warnings
        for chunk, vector in zip(text_chunks, vectors, strict=True):
            identifier = f"attachment:{request.attachment_id}:{actual_hash[:16]}:{chunk.number}"
            entities, entity_warnings = local_models.recognize_entities(chunk.text, identifier)
            warnings.extend(entity_warnings)
            chunk_provenance = {**provenance, "chunk_id": identifier, "chunk_number": chunk.number, "char_start": chunk.start, "char_end": chunk.end}
            chunks.append(DocumentChunk(id=identifier, chunk_number=chunk.number, text=chunk.text, char_start=chunk.start, char_end=chunk.end, content_hash=hashlib.sha256(chunk.text.encode("utf-8")).hexdigest(), embedding=vector, entities=entities, provenance=chunk_provenance))
    except HTTPException as error:
        detail = error.detail if isinstance(error.detail, dict) else {}
        contract_error(error.status_code, detail.get("code", "document_processing_failed"), detail.get("message", "Document processing failed"), DOCUMENT_PIPELINE_VERSION, metadata=metadata(provenance))
    return DocumentProcessResponse(file_name=request.file_name, mime_type=extracted.mime_type, sha256=actual_hash, content_hash=actual_hash, chunks=chunks, entities=[entity for chunk in chunks for entity in chunk.entities], warnings=list(dict.fromkeys(warnings)), **metadata(provenance))
