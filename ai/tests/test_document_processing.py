import hashlib
import io

import pytest
from docx import Document
from fastapi import HTTPException
from fastapi.testclient import TestClient
from openpyxl import Workbook
from pydantic import ValidationError
from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject

from app.config import CHUNK_CHARACTERS, settings
from app.domain.contracts import NEREntity, RAGSearchRequest, RAGSource
from app.extraction import MIME_TYPES, chunk_text, extract_text, normalize_text
from app.main import app
from app.pipelines import rag
from app.providers import local_models, openai_compatible

client = TestClient(app)


def docx_bytes():
    document = Document()
    document.add_paragraph("  Москва\u00a0 исследует  рыбу. ")
    table = document.add_table(rows=1, cols=2)
    table.cell(0, 0).text = "ВНИРО"
    table.cell(0, 1).text = "2026"
    document.add_paragraph("После таблицы")
    stream = io.BytesIO()
    document.save(stream)
    return stream.getvalue()


def pdf_bytes(with_text=False):
    writer = PdfWriter()
    page = writer.add_blank_page(width=400, height=400)
    if with_text:
        font = DictionaryObject({NameObject("/Type"): NameObject("/Font"), NameObject("/Subtype"): NameObject("/Type1"), NameObject("/BaseFont"): NameObject("/Helvetica")})
        page[NameObject("/Resources")] = DictionaryObject({NameObject("/Font"): DictionaryObject({NameObject("/F1"): font})})
        stream = DecodedStreamObject()
        stream.set_data(b"BT /F1 12 Tf 10 100 Td (Known research sentence) Tj ET")
        page[NameObject("/Contents")] = writer._add_object(stream)
    output = io.BytesIO()
    writer.write(output)
    return output.getvalue()


def test_docx_preserves_paragraph_and_table_order():
    result = extract_text(docx_bytes(), "report.docx", MIME_TYPES[".docx"])
    assert result.text == "Москва исследует рыбу. ВНИРО 2026 После таблицы"
    assert result.warnings == []


def test_xlsx_reads_all_sheets_and_cells():
    workbook = Workbook()
    workbook.active.append(["ВНИРО", 2026, None])
    workbook.create_sheet("Second").append(["Рыба", "Чистая"])
    stream = io.BytesIO()
    workbook.save(stream)
    workbook.close()
    result = extract_text(stream.getvalue(), "report.xlsx", MIME_TYPES[".xlsx"])
    assert result.text == "ВНИРО 2026 Рыба Чистая"


def test_csv_handles_bom_quotes_and_delimiters():
    data = '\ufeffname;value\n"Москва; центр";"a\nb"'.encode("utf-8")
    result = extract_text(data, "report.csv", "text/csv; charset=utf-8")
    assert result.text == "name value Москва; центр a b"


def test_pdf_extracts_existing_text_layer():
    assert extract_text(pdf_bytes(True), "report.pdf", "application/pdf").text == "Known research sentence"


@pytest.mark.parametrize("name,mime,data", [
    ("image.png", "image/png", b"\x89PNG\r\n"),
    ("image.jpg", "image/jpeg", b"\xff\xd8"),
    ("image.jpeg", "image/jpeg", b"\xff\xd8"),
    ("report.pdf", "application/pdf", pdf_bytes()),
    ("report.csv", "text/csv", b" , \n"),
    ("report.docx", "image/png", b"image"),
    ("report.csv", "text/csv", b"\x89PNG\r\n\x1a\n"),
    ("report.csv", "text/csv", b"\xff\xd8\xff"),
    ("report.csv", "text/csv", pdf_bytes()),
])
def test_unsupported_text_sources_have_stable_415(name, mime, data):
    response = client.post("/v1/document-process", files={"file": (name, data, mime)}, data={"import_file_id": "4"})
    assert response.status_code == 415
    detail = response.json()["detail"]
    assert detail["error"]["code"] == "unsupported_text_source"
    assert detail["pipeline_version"] == "document-ner-v1"
    assert detail["dimensions"] == 384
    assert detail["model"] == settings().ner_model
    assert detail["embedding_model"] == settings().embedding_model
    assert detail["provenance"]["import_file_id"] == 4


@pytest.mark.parametrize("name,mime", [("report.docx", MIME_TYPES[".docx"]), ("report.xlsx", MIME_TYPES[".xlsx"]), ("report.pdf", "application/pdf")])
def test_invalid_documents_return_sanitized_errors(name, mime):
    response = client.post("/v1/document-process", files={"file": (name, b"secret invalid content", mime)}, data={"import_file_id": "4"})
    assert response.status_code == 422
    assert response.json()["detail"]["error"]["code"] == "invalid_document"
    assert "secret invalid content" not in response.text


def test_text_byte_limit_does_not_split_unicode(monkeypatch):
    monkeypatch.setenv("AI_MAX_TEXT_BYTES", "1024")
    result = extract_text(("Рыба " * 1000).encode("utf-8"), "report.csv", "text/csv")
    assert len(result.text.encode("utf-8")) <= 1024
    assert "\ufffd" not in result.text
    assert result.warnings == ["text_truncated"]


def test_normalization_and_overlapping_chunks_cover_input():
    text = normalize_text("\x00  Ａ\tРыба\n" + "word " * 380)
    chunks, warnings = chunk_text(text)
    assert text.startswith("A Рыба ")
    assert warnings == []
    assert chunks[-1].end == len(text)
    assert all(chunk.text == text[chunk.start:chunk.end] and len(chunk.text) <= CHUNK_CHARACTERS for chunk in chunks)
    assert all(current.start < previous.end and current.end > previous.end for previous, current in zip(chunks, chunks[1:]))
    assert chunks == chunk_text(text)[0]


def test_chunk_limit_reports_incomplete_index(monkeypatch):
    monkeypatch.setenv("AI_MAX_CHUNKS", "1")
    text = "research " * 300
    chunks, warnings = chunk_text(text)
    assert len(chunks) == 1
    assert chunks[0].end < len(text)
    assert warnings == ["chunk_limit_reached"]


@pytest.mark.parametrize("size", [1, CHUNK_CHARACTERS, CHUNK_CHARACTERS + 1, CHUNK_CHARACTERS * 2])
def test_unbroken_text_chunk_boundaries(size):
    text = "я" * size
    chunks, warnings = chunk_text(text)
    assert chunks[0].start == 0
    assert chunks[-1].end == size
    assert warnings == []
    assert all(chunk.text == text[chunk.start:chunk.end] for chunk in chunks)


@pytest.mark.parametrize("vector,code", [
    ([0.1] * 383, "embedding_dimension_mismatch"),
    ([0.1] * 385, "embedding_dimension_mismatch"),
    ([float("nan")] + [0.1] * 383, "local_model_invalid_response"),
    ([float("inf")] + [0.1] * 383, "local_model_invalid_response"),
    ([True] + [0.1] * 383, "local_model_invalid_response"),
    (["0.1"] + [0.1] * 383, "local_model_invalid_response"),
    ([10 ** 400] + [0.1] * 383, "local_model_invalid_response"),
    ([0.0] * 384, "local_model_invalid_response"),
])
def test_embedding_rejects_malformed_vectors(vector, code):
    with pytest.raises(HTTPException) as raised:
        local_models.validate_embeddings([vector], 1)
    assert raised.value.detail["code"] == code


@pytest.mark.parametrize("batch", [None, [], [[0.1] * 384, [0.1] * 384], ["bad"]])
def test_embedding_rejects_bad_batch_shape(batch):
    with pytest.raises(HTTPException):
        local_models.validate_embeddings(batch, 1)


def test_entities_are_derived_only_from_source_offsets():
    entities, warnings = local_models.sanitize_entities([
        {"entity_group": "LOC", "word": "invented", "start": 0, "end": 6, "score": 0.9, "chunk_id": "spoof", "sql": "drop"},
        {"entity_group": "PERSON", "start": 0, "end": 6},
        {"entity_group": ["PER"], "start": 0, "end": 6},
        {"entity_group": "LOC", "start": -1, "end": 6},
        {"entity_group": "LOC", "start": 0, "end": 100},
        {"entity_group": "LOC", "start": True, "end": 6},
        {"entity_group": "LOC", "start": 0, "end": 6, "score": float("nan")},
        {"entity_group": "LOC", "start": 0, "end": 6, "score": 10 ** 400},
        "bad",
    ], "Москва ВНИРО", "chunk-1")
    assert [entity.model_dump() for entity in entities] == [{"type": "LOC", "value": "Москва", "normalized_value": "москва", "chunk_id": "chunk-1", "start": 0, "end": 6}]
    assert warnings == ["invalid_entities_discarded"]


@pytest.mark.parametrize("raw", [{}, None, "bad"])
def test_ner_rejects_invalid_top_level_output(raw):
    with pytest.raises(HTTPException) as raised:
        local_models.sanitize_entities(raw, "Москва", "chunk-1")
    assert raised.value.status_code == 502


def test_ner_contract_drops_extra_fields_and_rejects_unknown_types():
    entity = NEREntity(type="LOC", value="Москва", normalized_value="москва", chunk_id="one", start=0, end=6, secret="drop")
    assert "secret" not in entity.model_dump()
    with pytest.raises(ValidationError):
        NEREntity(type="SQL", value="x", normalized_value="x", chunk_id="one", start=0, end=1)


@pytest.fixture
def fake_local_models(monkeypatch):
    class EmbeddingModel:
        def encode(self, texts, **kwargs):
            return [[0.1] * 384 for _ in texts]

    class NERModel:
        def __call__(self, text):
            position = text.find("Москва")
            return [{"entity_group": "LOC", "start": position, "end": position + 6, "score": 0.9}] if position >= 0 else []

    monkeypatch.setattr(local_models, "_load_embedding", lambda *args: EmbeddingModel())
    monkeypatch.setattr(local_models, "_load_ner", lambda *args: NERModel())
    def no_provider(*args, **kwargs):
        pytest.fail("Local operation called the LLM provider")
    monkeypatch.setattr(openai_compatible, "provider_json", no_provider)


def test_document_pipeline_metadata_and_repeatability(fake_local_models):
    data = docx_bytes()
    form = {"import_file_id": "15", "sha256": hashlib.sha256(data).hexdigest()}
    responses = [client.post("/v1/document-process", files={"file": ("report.docx", data, MIME_TYPES[".docx"])}, data=form) for _ in range(2)]
    assert all(response.status_code == 200 for response in responses)
    result = responses[0].json()
    assert result == responses[1].json()
    assert result["pipeline_version"] == "document-ner-v1"
    assert result["dimensions"] == 384
    assert result["embedding_model"] == settings().embedding_model
    chunk = result["chunks"][0]
    assert len(chunk["embedding"]) == 384
    assert chunk["content_hash"] == hashlib.sha256(chunk["text"].encode()).hexdigest()
    assert chunk["entities"][0]["value"] == "Москва"
    assert chunk["entities"][0]["chunk_id"] == chunk["id"]
    assert chunk["provenance"]["import_file_id"] == 15
    assert result["provenance"]["import_file_id"] == 15
    assert "attachment_id" not in result
    assert "attachment_id" not in result["provenance"]
    assert "research_card_id" not in result["provenance"]
    assert "attachment_id" not in chunk["provenance"]
    assert chunk["id"].startswith("import_file:15:")
    assert "attachment" not in chunk["id"]
    assert result["sha256"] == form["sha256"]

def test_document_process_uses_neutral_name_when_upload_has_no_filename(monkeypatch):
    from types import SimpleNamespace

    from app.api import document

    seen = []
    monkeypatch.setattr(document, "run", lambda data, request: seen.append(request.file_name))
    upload = SimpleNamespace(
        filename="",
        content_type=MIME_TYPES[".docx"],
        file=io.BytesIO(b"unused"),
    )
    document.document_process(file=upload, import_file_id=15)
    assert seen == ["document"]



def test_embedding_route_is_local_with_sanitized_provenance(fake_local_models):
    response = client.post("/v1/embeddings", json={"text": "Москва", "source": {"id": "one", "secret": "drop"}})
    assert response.status_code == 200
    result = response.json()
    assert result["model"] == settings().embedding_model
    assert result["dimensions"] == 384
    assert result["pipeline_version"] == "embedding-v1"
    assert result["sources"] == [{"id": "one"}]
    assert "secret" not in response.text


def test_configured_wrong_dimensions_never_load_model(monkeypatch):
    monkeypatch.setenv("EMBEDDING_DIMENSIONS", "1536")
    def unexpected(*args):
        pytest.fail("Invalid configuration loaded a model")
    monkeypatch.setattr(local_models, "_load_embedding", unexpected)
    response = client.post("/v1/embeddings", json={"text": "hello"})
    assert response.status_code == 503
    detail = response.json()["detail"]
    assert detail["error"]["code"] == "embedding_dimension_mismatch"
    assert detail["dimensions"] == 384


def test_model_load_failure_is_sanitized_and_versioned(monkeypatch):
    def unavailable(*args):
        raise OSError("private model path and secret")
    monkeypatch.setattr(local_models, "_load_embedding", unavailable)
    response = client.post("/v1/document-process", files={"file": ("report.csv", "Москва".encode(), "text/csv")}, data={"import_file_id": "4"})
    assert response.status_code == 503
    assert "private model path" not in response.text
    detail = response.json()["detail"]
    assert detail["error"]["code"] == "local_model_unavailable"
    assert detail["pipeline_version"] == "document-ner-v1"
    assert detail["embedding_model"] == settings().embedding_model


def test_document_hash_mismatch_rejected_before_models(monkeypatch):
    def unexpected(*args):
        pytest.fail("Hash mismatch reached model")
    monkeypatch.setattr(local_models, "embed_texts", unexpected)
    response = client.post("/v1/document-process", files={"file": ("report.csv", b"hello", "text/csv")}, data={"import_file_id": "4", "sha256": "0" * 64})
    assert response.status_code == 422
    assert response.json()["detail"]["error"]["code"] == "content_hash_mismatch"


def test_rag_rejects_spoofed_source_ids():
    with pytest.raises(HTTPException) as raised:
        rag.run(RAGSearchRequest(query="what", sources=[RAGSource(id="authorized", text="safe")]), lambda prompt: '{"answer":"invented","source_ids":["unauthorized"]}')
    assert raised.value.status_code == 502
    assert raised.value.detail["pipeline_version"] == "rag-v2"
    assert raised.value.detail["model"]


def test_rag_accepts_fenced_json_and_reports_effective_model(monkeypatch):
    monkeypatch.setenv("LLM_PROVIDER", "gigachat")
    monkeypatch.setenv("LLM_MODEL", "default")
    result = rag.run(
        RAGSearchRequest(query="what", sources=[RAGSource(id="authorized", text="safe")]),
        lambda prompt: '```json\n{"answer":"found","source_ids":["authorized"]}\n```',
    )
    assert result["answer"] == "found"
    assert result["sources"][0]["id"] == "authorized"
    assert result["model"] == "GigaChat-3-Ultra"


def test_rag_rejects_duplicate_source_ids():
    with pytest.raises(HTTPException) as raised:
        rag.run(
            RAGSearchRequest(query="what", sources=[RAGSource(id="authorized", text="safe")]),
            lambda prompt: '{"answer":"found","source_ids":["authorized","authorized"]}',
        )
    assert raised.value.status_code == 502
    assert raised.value.detail["error"]["code"] == "provider_invalid_response"


def test_empty_rag_does_not_call_provider():
    def unexpected(prompt):
        pytest.fail("Empty retrieval called provider")
    result = rag.run(RAGSearchRequest(query="what", sources=[]), unexpected)
    assert result["answer"] == ""
    assert result["sources"] == []
    assert result["warnings"] == ["no_verified_sources"]


def test_rag_retains_only_authorized_source_provenance():
    source = RAGSource(id="one", text="verified", provenance={"attachment_id": 9, "chunk_number": 0})
    result = rag.run(RAGSearchRequest(query="what", sources=[source]), lambda prompt: '{"answer":"found","source_ids":["one"]}')
    assert result["sources"] == [source.model_dump(exclude_none=True)]
    assert result["provenance"] == {"source_ids": ["one"]}


def test_rag_rejects_duplicate_ids_and_unbounded_context():
    with pytest.raises(ValidationError):
        RAGSearchRequest(query="what", sources=[RAGSource(id="one", text="a"), RAGSource(id="one", text="b")])
    with pytest.raises(ValidationError):
        RAGSearchRequest(query="what", sources=[RAGSource(id=str(index), text="я" * 100000) for index in range(2)])


def test_invalid_request_never_echoes_input_and_preserves_metadata():
    response = client.post("/v1/embeddings", json={"text": ["private raw document text"]})
    assert response.status_code == 422
    assert "private raw document text" not in response.text
    detail = response.json()["detail"]
    assert detail["pipeline_version"] == "embedding-v1"
    assert detail["model"] == settings().embedding_model
    assert detail["dimensions"] == 384


def test_router_composition_exposes_document_and_llm_operations():
    import app.main as composition

    assert composition.__all__ == ["app"]
    paths = composition.app.openapi()["paths"]
    assert {"/v1/document-process", "/v1/embeddings", "/v1/rag-search", "/v1/conclusion-draft", "/v1/nl-search"} <= paths.keys()


def test_source_reference_values_cannot_smuggle_objects():
    from app.domain.provenance import source_references

    assert source_references([
        {"id": {"secret": "drop"}},
        {"id": "safe", "title": {"secret": "drop"}, "document_id": 22, "attachment_id": 9, "import_file_id": 15, "research_card_id": 3},
    ]) == [{"id": "safe", "document_id": 22, "research_card_id": 3}]


def test_embedding_model_is_initialized_once_across_requests(monkeypatch):
    import sys
    from types import SimpleNamespace

    calls = []

    class Model:
        def encode(self, texts, **kwargs):
            return [[0.1] * 384 for _ in texts]

    def initialize(name, device):
        calls.append((name, device))
        return Model()

    monkeypatch.setitem(sys.modules, "sentence_transformers", SimpleNamespace(SentenceTransformer=initialize))
    local_models._load_embedding.cache_clear()
    try:
        first = client.post("/v1/embeddings", json={"text": "first query"})
        second = client.post("/v1/embeddings", json={"text": "second query"})
        assert first.status_code == second.status_code == 200
        assert calls == [(settings().embedding_model, settings().device)]
    finally:
        local_models._load_embedding.cache_clear()


def test_document_rejects_bad_embedding_before_ner(monkeypatch):
    class Model:
        def encode(self, texts, **kwargs):
            return [[0.1] * 383 for _ in texts]

    def unexpected(*args):
        pytest.fail("Invalid embedding reached entity recognition")

    monkeypatch.setattr(local_models, "_load_embedding", lambda *args: Model())
    monkeypatch.setattr(local_models, "recognize_entities", unexpected)
    response = client.post("/v1/document-process", files={"file": ("report.csv", b"known sentence", "text/csv")}, data={"import_file_id": "4"})
    assert response.status_code == 502
    detail = response.json()["detail"]
    assert detail["error"]["code"] == "embedding_dimension_mismatch"
    assert detail["pipeline_version"] == "document-ner-v1"
    assert detail["dimensions"] == 384
