#!/usr/bin/env python3
"""Create versioned, sanitized DOCX fixtures from local ignored originals.

Inputs are kept under docs/user/ (ignored by Git). Outputs are deterministic and
contain Word-native placeholder runs while retaining the source page/table layout.
"""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import re
import unicodedata
import zipfile
from pathlib import Path
from xml.etree import ElementTree as ET

W = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
NS = {"w": W}
ET.register_namespace("w", W)

APPENDIX_FIELDS = [
    "{{row.number}}",
    "{{organization.name}}",
    "{{sample.zone}}",
    "{{sample.subzone}}",
    "{{sample.catch_area}}",
    "{{sample.catch_period}}",
    "{{sample.fish_species}}",
    "{{sample.measurements.Pb}}",
    "{{sample.measurements.Cd}}",
    "{{sample.measurements.Hg}}",
    "{{sample.measurements.As}}",
    "{{sample.measurements.nitrosamines}}",
    "{{sample.measurements.hch}}",
    "{{sample.measurements.ddt}}",
    "{{sample.measurements.pcb}}",
    "{{sample.measurements.cs137_134}}",
    "{{sample.measurements.sr90}}",
    "{{sample.parasitology}}",
]
PROTOCOL_FIELDS = [
    "{{sample.fish_species}}",
    "{{sample.age}}",
    "{{sample.finding.parasite}}",
    "{{sample.finding.prevalence}}",
    "{{sample.finding.intensity}}",
    "{{sample.finding.abundance}}",
]
SENSITIVE_PATTERNS = (
    re.compile(r"\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b", re.IGNORECASE),
    re.compile(r"\b\d{6}\s*,?\s*(?:г\.|город)\s*[А-ЯЁ]", re.IGNORECASE),
    re.compile(r"\b[А-ЯЁ][а-яё-]+\s+[А-ЯЁ]\.\s*[А-ЯЁ]\.(?!\w)"),
)

SOURCES = {
    "Протокол исследований.docx": ("Протокол исследований.docx", "protocol.docx", "protocol"),
    "Приложение А.docx": ("Приложение А.docx", "appendix-a-q3.docx", "appendix_a"),
    "Приложение А Форма 4 1 кв. 2022 г.docx": (
        "Приложение А  Форма 4  1 кв. 2022 г.docx",
        "appendix-a-q1.docx",
        "appendix_a",
    ),
    "Приложение 4 кв 2022.docx": ("Приложение 4 кв 2022.docx", "appendix-a-q4.docx", "appendix_a"),
}


def local_name(tag: str) -> str:
    return tag.rsplit("}", 1)[-1]


def register_namespaces(data: bytes) -> None:
    for _, namespace in ET.iterparse(io.BytesIO(data), events=("start-ns",)):
        prefix, uri = namespace
        ET.register_namespace(prefix, uri)


def paragraph_text(paragraph: ET.Element) -> str:
    return "".join(node.text or "" for node in paragraph.findall(".//w:t", NS))


def set_paragraph_text(paragraph: ET.Element, value: str) -> None:
    text_nodes = paragraph.findall(".//w:t", NS)
    if not text_nodes:
        run = ET.SubElement(paragraph, f"{{{W}}}r")
        text_nodes = [ET.SubElement(run, f"{{{W}}}t")]
    text_nodes[0].text = value
    if value[:1].isspace() or value[-1:].isspace():
        text_nodes[0].set("{http://www.w3.org/XML/1998/namespace}space", "preserve")
    else:
        text_nodes[0].attrib.pop("{http://www.w3.org/XML/1998/namespace}space", None)
    for node in text_nodes[1:]:
        node.text = ""


def cell_text(cell: ET.Element) -> str:
    return " ".join(paragraph_text(p) for p in cell.findall("./w:p", NS)).strip()


def set_cell_text(cell: ET.Element, value: str) -> None:
    paragraphs = cell.findall("./w:p", NS)
    if not paragraphs:
        paragraphs = [ET.SubElement(cell, f"{{{W}}}p")]
    set_paragraph_text(paragraphs[0], value)
    for paragraph in paragraphs[1:]:
        cell.remove(paragraph)


def sanitize_appendix_paragraph(text: str) -> str:
    if text == "ПРИЛОЖЕНИЕ А":
        return text
    if text.startswith("Информация о состоянии водных биологических ресурсов"):
        return "Информация о состоянии водных биологических ресурсов по химическим,"
    if text.startswith("радиологическим и паразитологическим показателям за"):
        return "радиологическим и паразитологическим показателям за {{card.year}} год"
    if text.startswith("Таблица А.1"):
        return "Таблица А.1 — {{card.report_title}} за {{card.year}} год ({{card.quarter}} квартал)"
    if "квартал" in text.lower():
        return "({{card.quarter}} квартал)"
    if text.startswith("Тюмень"):
        return "{{organization.city}} {{card.year}}"
    return "{{card.notes}}" if text.strip() else ""


def is_appendix_header(text: str) -> bool:
    return any(marker in text for marker in ("№ п/п", "Pb", "Cd", "Hg", "As", "Статистические показатели"))


def sanitize_appendix_table(table: ET.Element) -> None:
    sample_template_found = False
    for row in table.findall("./w:tr", NS):
        cells = row.findall("./w:tc", NS)
        texts = [cell_text(cell) for cell in cells]
        combined = " ".join(texts).strip()
        if not combined or is_appendix_header(combined):
            continue
        if "ПДК, мг/кг" in combined or "для нехищных рыб" in combined:
            continue
        nonempty = [index for index, value in enumerate(texts) if value]
        if len(nonempty) == 1 and any(word in combined.lower() for word in ("область", "край", "республика")):
            set_cell_text(cells[nonempty[0]], "{{region.name}}")
            continue
        if sample_template_found:
            table.remove(row)
            continue
        sample_template_found = True
        for index, cell in enumerate(cells):
            token = APPENDIX_FIELDS[index] if index < len(APPENDIX_FIELDS) else f"{{{{appendix_a.column_{index + 1}}}}}"
            if index == 0:
                token = "{{#samples}}" + token
            if index == len(cells) - 1:
                token += "{{/samples}}"
            set_cell_text(cell, token)

def sanitize_protocol_paragraph(text: str) -> str:
    if not text.strip():
        return ""
    if "Федеральное государственное бюджетное" in text:
        return "{{organization.name}}"
    if "Всероссийский научно-исследовательский институт" in text:
        return "{{organization.full_name}}"
    if text.startswith("ФГБНУ"):
        return "{{organization.short_name}}"
    if text.startswith("Тюменский филиал"):
        return "{{organization.branch}}"
    if "ЛАБОРАТОРИЯ" in text:
        return "{{organization.department}}"
    if "МОЛЕКУЛЯРНО-ГЕНЕТИЧЕСКОГО АНАЛИЗА" in text:
        return "{{organization.department_continuation}}"
    if text.startswith("Адрес:"):
        return "Адрес: {{organization.address}}"
    if text.startswith("ПРОТОКОЛ от"):
        return "ПРОТОКОЛ от {{card.protocol_date}}"
    if "ихтиопатологических исследований" in text:
        return "{{card.research_type}}"
    if text.startswith("Место отбора материала:"):
        return "Место отбора материала: {{card.water_body}}"
    if text.startswith("Дата отбора проб:"):
        return "Дата отбора проб: {{card.catch_date_start}} — {{card.catch_date_end}}"
    if text.startswith("Методы исследования:"):
        return "Методы исследования: {{card.methods}}"
    if text.startswith("Материал для исследования:"):
        return "Материал для исследования: {{samples.fish_species}}"
    if text.startswith("Количество исследованных рыб:"):
        return "Количество исследованных рыб: {{samples.examined_count}}"
    if text.startswith("Дата анализа:"):
        return "Дата анализа: {{card.analysis_date_start}} — {{card.analysis_date_end}}"
    if text.startswith("Результаты исследований") or text.startswith("Наибольшая доля") or text.startswith("При клиническом анализе"):
        return "{{card.findings}}"
    if text.startswith("Паразитологический анализ"):
        return "Паразитологический анализ: {{samples.parasitology}}"
    if text.startswith("Уровень заражения рыб"):
        return "{{samples.parasitology_summary}}"
    if text.startswith("Таблица 1"):
        return "Таблица 1 — {{samples.parasitology_table_title}}"
    if text.startswith("Заключение") or text.startswith("Состояние молоди") or text.startswith("По результатам паразитологических"):
        return "{{card.conclusion}}"
    if text == "Литература":
        return text
    if text.startswith("Используемое оборудование:"):
        return "Используемое оборудование: {{card.equipment}}"
    if "Заведующий лаборатории" in text or "молекулярно-генетического анализа" in text:
        return "{{organization.position}}"
    if "Тюменского филиала" in text:
        return "{{card.responsible_person}}"
    if text.startswith("Протокол подготовлен"):
        return "Протокол подготовлен в {{card.copy_count}} экземпляре"
    if text == "Окончание протокола":
        return text
    return "{{card.notes}}"


def sanitize_protocol_table(table: ET.Element) -> None:
    headers = ("Вид (форма) рыбы", "Статистические показатели зараженности", "ЭИ, экз.", "ИИ, экз.")
    for row in table.findall("./w:tr", NS):
        cells = row.findall("./w:tc", NS)
        texts = [cell_text(cell) for cell in cells]
        combined = " ".join(texts).strip()
        if "Адрес:" in combined:
            for index, cell in enumerate(cells):
                if texts[index].startswith("Адрес:"):
                    set_cell_text(cell, "Адрес: {{organization.address}}")
                elif texts[index]:
                    set_cell_text(cell, "")
            continue
        if not combined or any(marker in combined for marker in headers):
            continue
        if len([text for text in texts if text]) == 1 and "мая" in combined.lower():
            set_cell_text(cells[texts.index(combined)], "{{sample.date}}")
            continue
        for index, cell in enumerate(cells):
            token = PROTOCOL_FIELDS[index] if index < len(PROTOCOL_FIELDS) else f"{{{{protocol.column_{index + 1}}}}}"
            set_cell_text(cell, token)


def sanitize_document(data: bytes, kind: str) -> bytes:
    register_namespaces(data)
    root = ET.fromstring(data)
    body = root.find(".//w:body", NS)
    if body is None:
        raise ValueError("DOCX document.xml has no body")
    if kind == "appendix_a":
        for paragraph in body.findall("./w:p", NS):
            text = paragraph_text(paragraph)
            if text:
                set_paragraph_text(paragraph, sanitize_appendix_paragraph(text))
        for table in body.findall(".//w:tbl", NS):
            sanitize_appendix_table(table)
    else:
        in_references = False
        for paragraph in body.findall("./w:p", NS):
            text = paragraph_text(paragraph)
            if not text:
                continue
            if text == "Исполнитель:":
                in_references = False
            value = "{{card.references}}" if in_references else sanitize_protocol_paragraph(text)
            set_paragraph_text(paragraph, value)
            if text == "Литература":
                in_references = True
        for table in body.findall(".//w:tbl", NS):
            sanitize_protocol_table(table)
    for element in root.iter():
        if local_name(element.tag) in {"delText", "instrText", "delInstrText"}:
            element.text = ""
        for attribute in list(element.attrib):
            if local_name(attribute).lower() in {"author", "initials", "lastmodifiedby", "creator", "descr", "title"}:
                element.attrib[attribute] = ""
    return ET.tostring(root, encoding="utf-8", xml_declaration=True, short_empty_elements=True)


def sanitize_metadata(name: str, data: bytes) -> bytes:
    register_namespaces(data)
    root = ET.fromstring(data)
    if name == "docProps/core.xml":
        values = {
            "title": "Sanitized DOCX template",
            "creator": "Template fixture",
            "lastModifiedBy": "Template fixture",
            "revision": "1",
            "created": "2000-01-01T00:00:00Z",
            "modified": "2000-01-01T00:00:00Z",
            "lastPrinted": "",
            "subject": "",
            "keywords": "sanitized template",
            "description": "",
        }
        for child in root:
            child.text = values.get(local_name(child.tag), "")
    elif name == "docProps/app.xml":
        values = {"Application": "Microsoft Office Word", "AppVersion": "16.0000"}
        for child in root.iter():
            if child is not root and child.text is not None:
                child.text = values.get(local_name(child.tag), "")
    else:
        for element in root.iter():
            if element.text and element.text.strip():
                element.text = ""
    for element in root.iter():
        for attribute in list(element.attrib):
            if local_name(attribute).lower() in {"author", "initials", "lastmodifiedby", "creator", "descr", "title"}:
                element.attrib[attribute] = ""
    return ET.tostring(root, encoding="utf-8", xml_declaration=True, short_empty_elements=True)


def transform_part(name: str, data: bytes, kind: str) -> bytes:
    if name == "word/document.xml":
        transformed = sanitize_document(data, kind)
    elif name.endswith(".xml"):
        transformed = sanitize_metadata(name, data)
    else:
        return data
    return transformed


def source_for(source_dir: Path, expected_name: str) -> Path:
    wanted = unicodedata.normalize("NFC", expected_name)
    matches = [path for path in source_dir.glob("*.docx") if unicodedata.normalize("NFC", path.name) == wanted]
    if len(matches) != 1:
        raise FileNotFoundError(f"expected exactly one local source named {expected_name!r}; found {len(matches)}")
    return matches[0]


def digest(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def prepare(source_dir: Path, output_dir: Path) -> None:
    output_dir.mkdir(parents=True, exist_ok=True)
    manifest = {"version": 1, "assets": []}
    for _, (source_name, output_name, kind) in SOURCES.items():
        source_path = source_for(source_dir, source_name)
        output_path = output_dir / output_name
        with zipfile.ZipFile(source_path, "r") as source, zipfile.ZipFile(
            output_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9
        ) as target:
            for original_info in source.infolist():
                if original_info.filename.startswith(("word/media/", "word/embeddings/")):
                    raise ValueError(f"unreviewed embedded object in {source_path.name}: {original_info.filename}")
                content = source.read(original_info.filename)
                content = transform_part(original_info.filename, content, kind)
                info = zipfile.ZipInfo(original_info.filename, date_time=(2000, 1, 1, 0, 0, 0))
                info.compress_type = zipfile.ZIP_DEFLATED
                info.create_system = 3
                info.external_attr = original_info.external_attr
                info.extra = b""
                info.comment = b""
                target.writestr(info, content, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
        output_bytes = output_path.read_bytes()
        with zipfile.ZipFile(output_path) as check:
            text_values = []
            for part in check.namelist():
                if part.endswith(".xml"):
                    root = ET.fromstring(check.read(part))
                    text_values.extend(value.strip() for value in root.itertext() if value.strip())
        extracted = " ".join(text_values)
        if any(pattern.search(extracted) for pattern in SENSITIVE_PATTERNS):
            output_path.unlink(missing_ok=True)
            raise ValueError(f"sanitization left likely personal data in {output_name}")
        manifest["assets"].append(
            {
                "source": source_path.name,
                "source_sha256": digest(source_path.read_bytes()),
                "output": output_name,
                "output_sha256": digest(output_bytes),
                "template_type": kind,
            }
        )
    (output_dir / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2, sort_keys=True) + "\n",
        encoding="utf-8",
        newline="\n",
    )


def main() -> None:
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-dir", type=Path, default=root / "docs/user")
    parser.add_argument(
        "--output-dir", type=Path, default=root / "backend/internal/httpapi/testdata/docx-templates"
    )
    args = parser.parse_args()
    prepare(args.source_dir, args.output_dir)


if __name__ == "__main__":
    main()
