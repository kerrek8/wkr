import csv
import io
import re
import unicodedata
from collections.abc import Iterator
from dataclasses import dataclass
from pathlib import PurePath
from xml.etree.ElementTree import ParseError
from zipfile import BadZipFile, ZipFile

from fastapi import HTTPException

from .config import CHUNK_CHARACTERS, CHUNK_OVERLAP, MAX_UPLOAD_BYTES, settings
from .domain.errors import error_detail

MIME_TYPES = {
    ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    ".pdf": "application/pdf",
    ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    ".csv": "text/csv",
}


@dataclass(frozen=True)
class TextChunk:
    number: int
    text: str
    start: int
    end: int


@dataclass(frozen=True)
class ExtractedText:
    text: str
    mime_type: str
    warnings: list[str]


def normalize_text(text: str) -> str:
    text = unicodedata.normalize("NFKC", text)
    text = "".join(character for character in text if not unicodedata.category(character).startswith("C") or character.isspace())
    return re.sub(r"\s+", " ", text).strip()


def _archive_limit(data: bytes) -> None:
    with ZipFile(io.BytesIO(data)) as archive:
        entries = archive.infolist()
        if len(entries) > 10000 or sum(item.file_size for item in entries) > 64 * 1024 * 1024:
            raise HTTPException(413, error_detail("document_too_large", "Expanded document is too large"))


def _docx_parts(data: bytes) -> Iterator[str]:
    from docx import Document
    from docx.table import Table
    from docx.text.paragraph import Paragraph
    from lxml.etree import XMLSyntaxError

    try:
        document = Document(io.BytesIO(data))
    except XMLSyntaxError as error:
        raise HTTPException(422, error_detail("invalid_document", "Document cannot be parsed")) from error
    for block in document.iter_inner_content():
        if isinstance(block, Paragraph):
            yield block.text
        elif isinstance(block, Table):
            for row in block.rows:
                yield " ".join(cell.text for cell in row.cells)


def _pdf_parts(data: bytes) -> Iterator[str]:
    from pypdf import PdfReader
    from pypdf.errors import PyPdfError

    try:
        reader = PdfReader(io.BytesIO(data))
        if reader.is_encrypted:
            raise HTTPException(415, error_detail("unsupported_text_source", "Encrypted PDF is not a supported text source"))
        if len(reader.pages) > 1000:
            raise HTTPException(413, error_detail("document_too_large", "PDF has too many pages"))
        for page in reader.pages:
            yield page.extract_text() or ""
    except PyPdfError as error:
        raise HTTPException(422, error_detail("invalid_document", "Document cannot be parsed")) from error


def _xlsx_parts(data: bytes) -> Iterator[str]:
    from openpyxl import load_workbook

    workbook = load_workbook(io.BytesIO(data), read_only=True, data_only=True, keep_links=False)
    try:
        for sheet in workbook.worksheets:
            sheet.reset_dimensions()
            for row in sheet.iter_rows(values_only=True):
                yield " ".join(str(value) for value in row if value is not None)
    finally:
        workbook.close()


def _csv_parts(data: bytes) -> Iterator[str]:
    stream = io.StringIO(data.decode("utf-8-sig"), newline="")
    try:
        dialect = csv.Sniffer().sniff(stream.read(4096), delimiters=",;\t|")
    except csv.Error:
        dialect = csv.excel
    stream.seek(0)
    for row in csv.reader(stream, dialect):
        yield " ".join(row)


def extract_text(data: bytes, file_name: str, mime_type: str) -> ExtractedText:
    suffix = PurePath(file_name).suffix.lower()
    supplied_mime = mime_type.split(";", 1)[0].strip().lower()
    is_image = data.startswith(b"\x89PNG\r\n\x1a\n") or data.startswith(b"\xff\xd8\xff")
    if suffix not in MIME_TYPES or supplied_mime.startswith("image/") or is_image:
        raise HTTPException(415, error_detail("unsupported_text_source", "Only DOCX, text-layer PDF, XLSX and CSV are supported"))
    if len(data) > MAX_UPLOAD_BYTES:
        raise HTTPException(413, error_detail("document_too_large", "Document is too large"))
    canonical_mime = MIME_TYPES[suffix]
    allowed_mimes = {canonical_mime, "application/octet-stream", ""}
    if suffix == ".csv":
        allowed_mimes.update({"application/csv", "application/vnd.ms-excel", "text/plain"})
    if supplied_mime not in allowed_mimes:
        raise HTTPException(415, error_detail("unsupported_text_source", "Document type does not match its filename"))
    if suffix == ".csv" and (data.startswith(b"%PDF-") or data.startswith(b"PK\x03\x04") or b"\x00" in data):
        raise HTTPException(415, error_detail("unsupported_text_source", "Binary document is not a CSV text source"))
    budget = settings().max_text_bytes
    parts: list[str] = []
    warnings: list[str] = []
    iterator = None
    try:
        if suffix in {".docx", ".xlsx"}:
            _archive_limit(data)
        extractors = {".docx": _docx_parts, ".pdf": _pdf_parts, ".xlsx": _xlsx_parts, ".csv": _csv_parts}
        iterator = extractors[suffix](data)
        for part_number, part in enumerate(iterator):
            if part_number >= 100000:
                warnings.append("extraction_limit_reached")
                break
            normalized = normalize_text(part)
            if not normalized:
                continue
            encoded = normalized.encode("utf-8")
            separator = 1 if parts else 0
            if len(encoded) + separator > budget:
                remaining = encoded[:max(0, budget - separator)].decode("utf-8", errors="ignore").rstrip()
                if remaining:
                    parts.append(remaining)
                warnings.append("text_truncated")
                break
            parts.append(normalized)
            budget -= len(encoded) + separator
    except ImportError as error:
        raise HTTPException(503, error_detail("extraction_unavailable", "Document extraction dependency is unavailable")) from error
    except (ValueError, KeyError, TypeError, OSError, BadZipFile, ParseError, csv.Error) as error:
        raise HTTPException(422, error_detail("invalid_document", "Document cannot be parsed")) from error
    finally:
        if iterator is not None:
            iterator.close()
    text = " ".join(parts)
    if not text:
        raise HTTPException(415, error_detail("unsupported_text_source", "Document has no extractable text"))
    return ExtractedText(text, canonical_mime, warnings)


def chunk_text(text: str) -> tuple[list[TextChunk], list[str]]:
    chunks: list[TextChunk] = []
    start = 0
    maximum = settings().max_chunks
    while start < len(text) and len(chunks) < maximum:
        end = min(start + CHUNK_CHARACTERS, len(text))
        if end < len(text):
            boundary = text.rfind(" ", start + CHUNK_CHARACTERS // 2, end)
            if boundary > start:
                end = boundary
        while start < end and text[start].isspace():
            start += 1
        while end > start and text[end - 1].isspace():
            end -= 1
        if end > start:
            chunks.append(TextChunk(len(chunks), text[start:end], start, end))
        if end >= len(text):
            break
        start = max(start + 1, end - CHUNK_OVERLAP)
    warnings = ["chunk_limit_reached"] if chunks and chunks[-1].end < len(text) else []
    return chunks, warnings
