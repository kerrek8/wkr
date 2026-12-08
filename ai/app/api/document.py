import hashlib
from typing import Annotated

from fastapi import APIRouter, File, Form, UploadFile

from ..config import MAX_UPLOAD_BYTES
from ..domain.contracts import DOCUMENT_PIPELINE_VERSION, DocumentProcessRequest, DocumentProcessResponse
from ..domain.errors import contract_error
from ..pipelines.document import metadata, run

router = APIRouter()


@router.post("/v1/document-process", response_model=DocumentProcessResponse)
def document_process(
    file: Annotated[UploadFile, File()],
    research_card_id: Annotated[int, Form(gt=0)],
    attachment_id: Annotated[int, Form(gt=0)],
    sha256: Annotated[str | None, Form(pattern=r"^[a-fA-F0-9]{64}$")] = None,
) -> DocumentProcessResponse:
    provenance = {"research_card_id": research_card_id, "attachment_id": attachment_id}
    try:
        data = file.file.read(MAX_UPLOAD_BYTES + 1)
        if len(data) > MAX_UPLOAD_BYTES:
            contract_error(413, "document_too_large", "Document is too large", DOCUMENT_PIPELINE_VERSION, metadata=metadata(provenance))
        file_name = (file.filename or "attachment").replace("\\", "/").rsplit("/", 1)[-1]
        if not file_name or len(file_name) > 255 or len(file.content_type or "") > 200:
            contract_error(422, "invalid_document_metadata", "Document metadata exceeds its limit", DOCUMENT_PIPELINE_VERSION, metadata=metadata(provenance))
        request = DocumentProcessRequest(research_card_id=research_card_id, attachment_id=attachment_id, file_name=file_name, mime_type=file.content_type or "application/octet-stream", sha256=sha256 or hashlib.sha256(data).hexdigest())
        return run(data, request)
    finally:
        file.file.close()
