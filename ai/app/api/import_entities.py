from pathlib import PurePath
from typing import Annotated

from fastapi import APIRouter, File, Form, UploadFile

from ..config import MAX_UPLOAD_BYTES
from ..domain.contracts import IMPORT_ENTITY_PIPELINE_VERSION, ImportEntityRequest, ImportEntityResponse
from ..domain.errors import contract_error
from ..pipelines.import_entities import metadata, run

router = APIRouter()


@router.post("/v1/import-entities", response_model=ImportEntityResponse)
def import_entities(
    file: Annotated[UploadFile, File()],
    import_file_id: Annotated[int, Form(gt=0)],
    sha256: Annotated[str, Form(pattern=r"^[a-fA-F0-9]{64}$")],
) -> ImportEntityResponse:
    provenance = {"import_file_id": import_file_id}
    try:
        data = file.file.read(MAX_UPLOAD_BYTES + 1)
        if len(data) > MAX_UPLOAD_BYTES:
            contract_error(413, "document_too_large", "Document is too large", IMPORT_ENTITY_PIPELINE_VERSION, metadata=metadata(provenance))

        file_name = (file.filename or "document").replace("\\", "/").rsplit("/", 1)[-1]
        if not file_name or len(file_name) > 255 or len(file.content_type or "") > 200:
            contract_error(422, "invalid_document_metadata", "Document metadata exceeds its limit", IMPORT_ENTITY_PIPELINE_VERSION, metadata=metadata(provenance))
        if PurePath(file_name).suffix.lower() != ".docx":
            contract_error(415, "unsupported_text_source", "Only DOCX documents are supported", IMPORT_ENTITY_PIPELINE_VERSION, metadata=metadata(provenance))

        request = ImportEntityRequest(
            import_file_id=import_file_id,
            file_name=file_name,
            mime_type=file.content_type or "application/octet-stream",
            sha256=sha256,
        )
        return run(data, request)
    finally:
        file.file.close()
