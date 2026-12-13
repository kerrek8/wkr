import hashlib
import io

import pytest
from docx import Document
from fastapi.testclient import TestClient

from app.extraction import MIME_TYPES, extract_text
from app.domain.contracts import NEREntity
from app.main import app
from app.providers import local_models

client = TestClient(app)


def docx_bytes(text: str) -> bytes:
    document = Document()
    document.add_paragraph(text)
    stream = io.BytesIO()
    document.save(stream)
    return stream.getvalue()


def test_import_entities_returns_document_offsets_without_embeddings(monkeypatch):
    content = docx_bytes("Начало Москва Конец.")
    extracted = extract_text(content, "report.docx", MIME_TYPES[".docx"])
    expected_start = extracted.text.index("Москва")
    seen_chunks = []

    def recognize(chunk_text, chunk_id):
        seen_chunks.append(chunk_text)
        start = chunk_text.index("Москва")
        return ([NEREntity(type="LOC", value="Москва", normalized_value="москва", chunk_id=chunk_id, start=start, end=start + len("Москва"))], [])

    def forbid_embeddings(*args, **kwargs):
        pytest.fail("Import entity extraction must not calculate embeddings")

    monkeypatch.setattr(local_models, "recognize_entities", recognize)
    monkeypatch.setattr(local_models, "embed_texts", forbid_embeddings)
    sha256 = hashlib.sha256(content).hexdigest()

    response = client.post(
        "/v1/import-entities",
        files={"file": ("report.docx", content, MIME_TYPES[".docx"])},
        data={"import_file_id": "42", "sha256": sha256},
    )

    assert response.status_code == 200, response.text
    result = response.json()
    assert result["status"] == "succeeded"
    assert result["pipeline_version"] == "import-entity-ner-v1"
    assert result["import_file_id"] == 42
    assert result["sha256"] == sha256
    assert result["entities"] == [
        {
            "type": "LOC",
            "value": "Москва",
            "normalized_value": "москва",
            "start": expected_start,
            "end": expected_start + len("Москва"),
        }
    ]
    assert seen_chunks == [extracted.text]
    assert result["provenance"]["import_file_id"] == 42
    assert "chunks" not in result
    assert "embedding_model" not in result


def test_import_entities_returns_empty_entity_list(monkeypatch):
    content = docx_bytes("Фрагмент без распознанных сущностей.")
    monkeypatch.setattr(local_models, "recognize_entities", lambda *_: ([], []))
    monkeypatch.setattr(local_models, "embed_texts", lambda *_: pytest.fail("embeddings were requested"))

    response = client.post(
        "/v1/import-entities",
        files={"file": ("report.docx", content, MIME_TYPES[".docx"])},
        data={"import_file_id": "7", "sha256": hashlib.sha256(content).hexdigest()},
    )

    assert response.status_code == 200, response.text
    assert response.json()["entities"] == []
    assert response.json()["status"] == "succeeded"


def test_import_entities_rejects_hash_mismatch(monkeypatch):
    content = docx_bytes("Hash mismatch must not reach NER.")

    def unexpected(*args, **kwargs):
        pytest.fail("Hash mismatch reached the NER model")

    monkeypatch.setattr(local_models, "recognize_entities", unexpected)
    response = client.post(
        "/v1/import-entities",
        files={"file": ("report.docx", content, MIME_TYPES[".docx"])},
        data={"import_file_id": "7", "sha256": "0" * 64},
    )

    assert response.status_code == 422
    assert response.json()["detail"]["error"]["code"] == "content_hash_mismatch"


def test_import_entities_limits_results_and_marks_partial(monkeypatch):
    content = docx_bytes("рыба " * 200)

    def recognize(chunk_text, chunk_id):
        return (
            [
                NEREntity(
                    type="LOC",
                    value=f"{chunk_id}-{index}",
                    normalized_value=f"{chunk_id}-{index}",
                    chunk_id=chunk_id,
                    start=index % len(chunk_text),
                    end=index % len(chunk_text) + 1,
                )
                for index in range(1500)
            ],
            [],
        )

    monkeypatch.setattr(local_models, "recognize_entities", recognize)
    monkeypatch.setattr(local_models, "embed_texts", lambda *_: pytest.fail("embeddings were requested"))
    response = client.post(
        "/v1/import-entities",
        files={"file": ("report.docx", content, MIME_TYPES[".docx"])},
        data={"import_file_id": "9", "sha256": hashlib.sha256(content).hexdigest()},
    )

    assert response.status_code == 200, response.text
    result = response.json()
    assert result["status"] == "partial"
    assert len(result["entities"]) == 2048
    assert "entity_limit_reached" in result["warnings"]
