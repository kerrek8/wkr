#!/usr/bin/env python3
"""Prepare deterministic Word templates from the four local, ignored DOCX originals."""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import re
import unicodedata
import zipfile
from pathlib import Path

from docx import Document
from docx.document import Document as WordDocument
from docx.opc.constants import RELATIONSHIP_TYPE as RT
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.text.paragraph import Paragraph
from lxml import etree

SOURCES = (
    ("Протокол исследований.docx", "protocol.docx", "protocol"),
    ("Приложение А  Форма 4  1 кв. 2022 г.docx", "appendix-a-q1.docx", "appendix_a"),
    ("Приложение А.docx", "appendix-a-q3.docx", "appendix_a"),
    ("Приложение 4 кв 2022.docx", "appendix-a-q4.docx", "appendix_a"),
)
APPENDIX_FIELDS = (
    "row.number", "organization.name", "sample.zone", "sample.subzone", "sample.catch_area",
    "sample.catch_period", "sample.fish_species", "sample.measurements.pb", "sample.measurements.cd",
    "sample.measurements.hg", "sample.measurements.as", "sample.measurements.nitrosamines",
    "sample.measurements.hch", "sample.measurements.ddt", "sample.measurements.pcb",
    "sample.measurements.cs137_134", "sample.measurements.sr90", "sample.parasitology",
)
PROTOCOL_FIELDS = (
    "sample.fish_species", "sample.age", "sample.finding.parasite", "sample.finding.prevalence",
    "sample.finding.intensity", "sample.finding.amplitude",
)
SENSITIVE_PATTERNS = (
    re.compile(r"\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b", re.IGNORECASE),
    re.compile(r"\b\d{6}\s*,?\s*(?:г\.|город)\s*[А-ЯЁ]", re.IGNORECASE),
    re.compile(r"\b[А-ЯЁ][а-яё-]+\s+[А-ЯЁ]\.\s*[А-ЯЁ]\.(?!\w)"),
)


def remove(element) -> None:
    element.getparent().remove(element)


def set_paragraph(paragraph: Paragraph, text: str) -> None:
    """Keep paragraph and run formatting, not source fields, tabs or trailing runs."""
    runs = paragraph.runs
    paragraph.clear()
    if not text:
        return
    if not runs:
        paragraph.add_run(text)
        return
    first = runs[0]
    paragraph._p.append(first._r)
    label, separator, value = text.partition(": ")
    if separator and len(runs) > 1:
        first.text = label + separator
        paragraph._p.append(runs[-1]._r)
        runs[-1].text = value
    else:
        first.text = text


def set_cell(cell, text: str) -> None:
    paragraph = cell.p_lst[0]
    for child in list(cell):
        if child is not paragraph and child.tag != qn("w:tcPr"):
            cell.remove(child)
    set_paragraph(Paragraph(paragraph, cell), text)


def row_text(row) -> str:
    return " ".join(p.text for p in row.iter(qn("w:p"))).strip()


def prepare_rows(table, section: str, fields: tuple[str, ...], group: str) -> None:
    rows = table._tbl.tr_lst
    if (len(rows) < 4 or len(table.columns) != len(fields)
            or len(rows[2].tc_lst) != 1 or rows[2].tc_lst[0].grid_span != len(fields)):
        raise ValueError(f"unexpected {section} table layout")
    for row in rows[:2]:
        props = row.get_or_add_trPr()
        if props.find(qn("w:tblHeader")) is None:
            props.append(OxmlElement("w:tblHeader"))
    set_cell(rows[2].tc_lst[0], "{{" + group + "}}")
    cells = rows[3].tc_lst
    if len(cells) != len(fields) or any(c.grid_span != 1 or c.vMerge for c in cells):
        raise ValueError(f"invalid {section} prototype row")
    for index, (cell, field) in enumerate(zip(cells, fields, strict=True)):
        token = "{{" + field + "}}"
        if index == 0:
            token = "{{#" + section + "}}" + token
        if index == len(fields) - 1:
            token += "{{/" + section + "}}"
        set_cell(cell, token)
    for row in rows[4:]:
        remove(row)


def prepare_appendix(document: WordDocument) -> None:
    tables = document.tables
    table = tables[0]
    rows = table._tbl.tr_lst
    if (len(rows) < 4 or "№ п/п" not in row_text(rows[0]) or "Паразиты" not in row_text(rows[0])
            or [row_text(c) for c in rows[1].tc_lst[7:11]] != ["Pb", "Cd", "Hg", "As"]):
        raise ValueError("unexpected Appendix A headers or indicator order")
    limits, note = tables[-1]._tbl.tr_lst[-2:]
    if (len(limits.tc_lst) != 12 or "ПДК, мг/кг" not in row_text(limits)
            or len(note.tc_lst) != 1 or "для нехищных рыб" not in row_text(note)):
        raise ValueError("missing Appendix A limits or footnote")
    prepare_rows(table, "samples", APPENDIX_FIELDS, "region.name")

    # Some continuation pages split a radionuclide column into two grid cells.
    # Align their footer to the first page's logical columns, not the last grid.
    widths = [column.width for column in table.columns]
    for row, spans in ((limits, (7,) + (1,) * 11), (note, (18,))):
        offset = 0
        for cell, span in zip(row.tc_lst, spans, strict=True):
            cell.grid_span = span
            cell.width = sum(widths[offset:offset + span])
            offset += span
        table._tbl.append(row)

    # The source manually paginates each landscape table in a new section.
    # Keep the cover section and one flowing landscape table with repeating headers.
    for sibling in list(table._tbl.itersiblings()):
        if sibling.tag != qn("w:sectPr"):
            remove(sibling)
    heading = "Информация о состоянии водных биологических ресурсов по химическим,"
    continuation = "радиологическим и паразитологическим показателям за {{card.year}} год"
    quarter = "({{card.quarter}} квартал)"
    replacements = (
        "ПРИЛОЖЕНИЕ А", heading, continuation, quarter, "{{organization.city}} {{card.year}}",
        f"Таблица А.1 – {heading} {continuation} {quarter}",
    )
    paragraphs = [p for p in document.paragraphs if p.text.strip()]
    if len(paragraphs) != len(replacements) or not paragraphs[-1].text.startswith("Таблица А.1"):
        raise ValueError("unexpected Appendix A cover or caption")
    for paragraph, replacement in zip(paragraphs, replacements, strict=True):
        set_paragraph(paragraph, replacement)


def prepare_protocol(document: WordDocument) -> None:
    address, results = document.tables
    cells = address._tbl.tr_lst[0].tc_lst
    if len(address.rows) != 1 or len(cells) != 2 or "Адрес:" not in row_text(address._tbl):
        raise ValueError("unexpected protocol letterhead")
    set_cell(cells[0], "Адрес: {{organization.address}}")
    set_cell(cells[1], "")
    if [row_text(cell) for cell in results._tbl.tr_lst[0].tc_lst[:3]] != [
        "Вид (форма) рыбы", "Возраст", "Вид паразита",
    ]:
        raise ValueError("missing protocol results header")
    prepare_rows(results, "findings", PROTOCOL_FIELDS, "sample.date")

    # Only the first paragraph of each narrative is a prototype. Repeating the
    # replacement for every source paragraph would print the full text repeatedly.
    paragraphs = [p for p in document.paragraphs if p.text.strip()]
    organization = ("name", "full_name", "short_name", "branch", "department", "department_continuation")
    for paragraph, name in zip(paragraphs[:6], organization, strict=True):
        set_paragraph(paragraph, "{{organization." + name + "}}")
    if not paragraphs[6].text.startswith("ПРОТОКОЛ от"):
        raise ValueError("unexpected protocol heading")
    set_paragraph(paragraphs[6], "ПРОТОКОЛ от {{card.protocol_date}}")
    set_paragraph(paragraphs[7], "{{card.research_type}}")
    sections = {
        "Место отбора материала:": "Место отбора материала: {{card.water_body}}",
        "Дата отбора проб:": "Дата отбора проб: {{card.catch_date_start}} — {{card.catch_date_end}}",
        "Методы исследования:": "Методы исследования: {{card.methods}}",
        "Материал для исследования:": "Материал для исследования: {{samples.fish_species}}",
        "Количество исследованных рыб:": "Количество исследованных рыб: {{samples.examined_count}}",
        "Дата анализа:": "Дата анализа: {{card.analysis_date_start}} — {{card.analysis_date_end}}",
        "Результаты исследований": "Результаты исследований: {{card.findings}}",
        "Паразитологический анализ": "Паразитологический анализ: {{samples.parasitology}}",
        "Таблица 1": "Таблица 1 — {{samples.parasitology_table_title}}",
        "Заключение": "Заключение: {{card.conclusion}}",
        "Литература": "Литература",
        "Используемое оборудование:": "Используемое оборудование: {{card.notes}}",
        "Исполнитель:": "Исполнитель:",
        "Протокол подготовлен": "Протокол подготовлен в {{card.copy_count}} экземпляре",
        "Окончание протокола": "Окончание протокола",
    }
    following = {"Литература": ["{{card.references}}"],
                 "Исполнитель:": ["{{organization.position}}", "{{card.responsible_person}}"]}
    pending = []
    for paragraph in paragraphs[8:]:
        text = paragraph.text.strip()
        key = next((key for key in sections if text.startswith(key)), None)
        if key:
            if pending:
                raise ValueError("incomplete protocol section")
            set_paragraph(paragraph, sections.pop(key))
            pending = following.get(key, [])
        elif pending:
            set_paragraph(paragraph, pending.pop(0))
        else:
            remove(paragraph._p)
    if sections or pending:
        raise ValueError("missing protocol section")


def clean_package(document: WordDocument) -> None:
    # python-docx follows relationships when saving. Detach all non-layout parts,
    # including properties, header/footer stories, comments, custom XML and media.
    layout = {RT.STYLES, RT.SETTINGS, RT.NUMBERING, RT.FONT_TABLE, RT.THEME, RT.WEB_SETTINGS}
    for owner, keep in ((document.part.package, {RT.OFFICE_DOCUMENT}), (document.part, layout)):
        for rid, rel in list(owner.rels.items()):
            if rel.is_external or rel.reltype not in keep:
                del owner.rels[rid]
    for part in document.part.package.parts:
        if part is not document.part and part.rels:
            raise ValueError("unreviewed embedded layout dependency")
        if not hasattr(part, "element"):
            continue
        root = part.element
        for node in root.xpath(".//w:r[w:rPr/w:vanish or w:rPr/w:webHidden or w:rPr/w:specVanish]"):
            remove(node)
        for node in root.xpath(".//comment() | .//processing-instruction()"):
            remove(node)
        for node in list(root.iter()):
            name = etree.QName(node).localname
            if name in {"docId", "rsids", "rsid", "proofErr", "bookmarkStart", "bookmarkEnd",
                        "headerReference", "footerReference", "footnotePr", "endnotePr", "lastRenderedPageBreak",
                        "commentRangeStart", "commentRangeEnd", "commentReference", "trackRevisions",
                        "del", "moveFrom", "ins", "moveTo", "dataBinding"} or name.endswith("PrChange"):
                remove(node)
            for key in list(node.attrib):
                attr = etree.QName(key).localname
                if attr.startswith("rsid") or attr in {"paraId", "textId", "author", "initials", "descr", "title"}:
                    del node.attrib[key]


def template_bytes(source: bytes, kind: str) -> bytes:
    document = Document(io.BytesIO(source))
    clean_package(document)
    if kind == "appendix_a":
        prepare_appendix(document)
    else:
        prepare_protocol(document)
    rows = document.tables[-1]._tbl.tr_lst
    for row in rows[:2] + rows[4:]:
        text = row_text(row)
        if any(delimiter in text for delimiter in ("{{", "${", "<<")):
            raise ValueError("unexpected placeholder in a fixed row")
    stream = io.BytesIO()
    document.save(stream)
    # Normalize only the ZIP container. Preserve Word's XML namespace prefixes,
    # original formatting parts and python-docx's relationship/content-type graph.
    result = io.BytesIO()
    with zipfile.ZipFile(stream) as archive, zipfile.ZipFile(result, "w") as output:
        for name in sorted(archive.namelist()):
            data = archive.read(name)
            root = etree.fromstring(data)
            if name == "word/document.xml":
                forbidden = {"instrText", "delText", "delInstrText", "fldSimple", "drawing", "pict", "object",
                             "txbxContent", "customXml", "sdt", "altChunk", "hyperlink", "footnoteReference",
                             "endnoteReference", "vanish", "webHidden", "specVanish"}
                if any(etree.QName(node).localname in forbidden for node in root.iter()):
                    raise ValueError("unreviewed content in template body")
            elif any(s.strip() for s in root.itertext()):
                raise ValueError(f"unexpected text outside template body: {name}")
            text = "".join(root.itertext())
            attrs = " ".join(value for node in root.iter() for value in node.attrib.values())
            if any(pattern.search(text) or pattern.search(attrs) for pattern in SENSITIVE_PATTERNS):
                raise ValueError(f"sanitization left likely personal data in {name}")
            info = zipfile.ZipInfo(name, date_time=(2000, 1, 1, 0, 0, 0))
            info.create_system = 3
            output.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
    return result.getvalue()


def source_for(source_dir: Path, expected_name: str) -> Path:
    wanted = unicodedata.normalize("NFC", expected_name)
    matches = [path for path in source_dir.glob("*.docx") if unicodedata.normalize("NFC", path.name) == wanted]
    if len(matches) != 1:
        raise FileNotFoundError(f"expected exactly one local source named {expected_name!r}; found {len(matches)}")
    return matches[0]


def prepare(source_dir: Path, output_dir: Path) -> None:
    if source_dir.resolve() == output_dir.resolve():
        raise ValueError("choose an output directory separate from the originals")
    output_dir.mkdir(parents=True, exist_ok=True)
    assets = []
    for source_name, output_name, kind in SOURCES:
        path = source_for(source_dir, source_name)
        source = path.read_bytes()
        output = template_bytes(source, kind)
        (output_dir / output_name).write_bytes(output)
        assets.append({
            "source": path.name,
            "source_sha256": hashlib.sha256(source).hexdigest(),
            "output": output_name,
            "output_sha256": hashlib.sha256(output).hexdigest(),
            "template_type": kind,
        })
    (output_dir / "manifest.json").write_text(
        json.dumps({"version": 1, "assets": assets}, ensure_ascii=False, indent=2, sort_keys=True) + "\n",
        encoding="utf-8", newline="\n",
    )


def main() -> None:
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-dir", "--input", type=Path, default=root / "docs/user")
    parser.add_argument("--output-dir", "--output", type=Path, required=True)
    args = parser.parse_args()
    prepare(args.source_dir, args.output_dir)


if __name__ == "__main__":
    main()
