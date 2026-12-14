import hashlib
import io
import json
import os
import re
import tempfile
import unittest
import zipfile
from pathlib import Path

from docx import Document
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from lxml import etree

from scripts import prepare_docx_templates as templates


def saved(document):
    stream = io.BytesIO()
    document.save(stream)
    return stream.getvalue()


def row_content(row):
    return ["".join(node.text or "" for node in c.iter(qn("w:t"))) for c in row._tr.tc_lst]


class SanitizationTests(unittest.TestCase):
    def test_strips_non_body_stories_hidden_runs_and_revision_metadata(self):
        doc = Document()
        doc.core_properties.author = "private-author"
        doc.sections[0].header.paragraphs[0].text = "private-header"
        doc.sections[0].footer.paragraphs[0].text = "private-footer"
        p = doc.add_paragraph("visible")
        p.add_run("private-hidden").font.hidden = True
        p._p.set(qn("w:rsidR"), "01020304")
        deleted = OxmlElement("w:del")
        deleted.set(qn("w:author"), "private-editor")
        p._p.append(deleted)
        templates.clean_package(doc)
        with zipfile.ZipFile(io.BytesIO(saved(doc))) as archive:
            for name in archive.namelist():
                self.assertFalse(name.startswith(("docProps/", "customXml/", "word/footer", "word/header")))
                self.assertNotIn(b"private-", archive.read(name))
            body = archive.read("word/document.xml")
            self.assertIn(b"visible", body)
            self.assertNotIn(b"rsidR", body)
            self.assertNotIn(b"footerReference", body)

    def test_no_trailing_source_content_in_formatted_cell(self):
        doc = Document()
        cell = doc.add_table(rows=1, cols=1).cell(0, 0)
        paragraph = cell.paragraphs[0]
        paragraph.add_run("label: ").bold = True
        paragraph.add_run("private-value\t\n")
        cell.add_paragraph("private-tail")
        templates.set_cell(cell._tc, "label: {{card.methods}}")
        self.assertEqual(cell.text, "label: {{card.methods}}")
        self.assertTrue(cell.paragraphs[0].runs[0].bold)
        self.assertFalse(cell.paragraphs[0].runs[-1].bold)


@unittest.skipUnless(os.getenv("VNIRO_GOLDEN_DIR"), "local original DOCX files required")
class OriginalTemplateTests(unittest.TestCase):
    def test_prepared_documents(self):
        source = Path(os.environ["VNIRO_GOLDEN_DIR"])
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp)
            templates.prepare(source, output)
            assets = json.loads((output / "manifest.json").read_text(encoding="utf-8"))["assets"]
            self.assertEqual({a["output"] for a in assets}, {
                "protocol.docx", "appendix-a-q1.docx", "appendix-a-q3.docx", "appendix-a-q4.docx",
            })
            for asset in assets:
                with self.subTest(template=asset["output"]):
                    original = (source / asset["source"]).read_bytes()
                    prepared = (output / asset["output"]).read_bytes()
                    self.assertEqual(hashlib.sha256(original).hexdigest(), asset["source_sha256"])
                    self.assertEqual(hashlib.sha256(prepared).hexdigest(), asset["output_sha256"])
                    self.assertTrue(prepared == templates.template_bytes(original, asset["template_type"]))
                    self.check_document(Document(io.BytesIO(original)), prepared, asset["template_type"])

    def check_document(self, source, prepared, kind):
        doc = Document(io.BytesIO(prepared))
        with zipfile.ZipFile(io.BytesIO(prepared)) as archive:
            for name in archive.namelist():
                self.assertFalse(name.startswith(("docProps/", "customXml/", "word/footer", "word/header",
                                                  "word/comments", "word/media/", "word/embeddings/")))
                root = etree.fromstring(archive.read(name))
                if name != "word/document.xml":
                    self.assertFalse(any(s.strip() for s in root.itertext()))
                self.assertFalse(any(node.get("TargetMode") == "External" for node in root.iter()))
                self.assertFalse(any(etree.QName(node).localname in {
                    "delText", "instrText", "vanish", "webHidden", "ins", "del", "docId", "rsids", "rsid",
                } for node in root.iter()))
        # Do not include original document text in assertion diagnostics.
        original_texts = {p.text.strip() for p in source.paragraphs if p.text.strip()}
        allowed = {"Исполнитель:", "Литература", "Окончание протокола", "ПРИЛОЖЕНИЕ А",
                   "Информация о состоянии водных биологических ресурсов по химическим,"}
        self.assertFalse(any(p.text.strip() in original_texts - allowed for p in doc.paragraphs))
        appendix = kind == "appendix_a"
        self.assertEqual(len(doc.tables), 1 if appendix else 2)
        self.assertEqual(len(doc.sections), 2 if appendix else 1)
        for before, after in zip(source.sections, doc.sections):
            for field in ("page_width", "page_height", "left_margin", "right_margin", "top_margin", "bottom_margin"):
                self.assertEqual(getattr(before, field), getattr(after, field))
        table = doc.tables[-1]
        prototype = source.tables[0 if appendix else 1]
        self.assertEqual([c.width for c in table.columns], [c.width for c in prototype.columns])
        self.assertEqual(len(table.rows), 6 if appendix else 4)
        for row in table.rows:
            self.assertEqual(sum(c.grid_span for c in row._tr.tc_lst), len(table.columns))
        for old, new in zip(prototype.rows[:2], table.rows[:2], strict=True):
            self.assertTrue(row_content(new) == row_content(old))
            self.assertTrue(new._tr.xpath("./w:trPr/w:tblHeader"))
            self.assertEqual([c.vMerge for c in new._tr.tc_lst], [c.vMerge for c in old._tr.tc_lst])
        text = "".join(t.text or "" for t in doc._element.iter(qn("w:t")))
        tokens = re.findall(r"{{([^{}]+)}}", text)
        section = "samples" if appendix else "findings"
        self.assertEqual([t for t in tokens if t.startswith(("#", "/"))], ["#" + section, "/" + section])
        cells = row_content(table.rows[3])
        self.assertTrue(cells[0].startswith("{{#" + section + "}}"))
        self.assertTrue(cells[-1].endswith("{{/" + section + "}}"))
        self.assertTrue(all(re.fullmatch(r"(?:{{#\w+}})?{{[a-z0-9._]+}}(?:{{/\w+}})?", c) for c in cells))
        if appendix:
            self.assertEqual(row_content(table.rows[2]), ["{{region.name}}"])
            keys = "pb cd hg as nitrosamines hch ddt pcb cs137_134 sr90".split()
            self.assertEqual(cells[7:17], ["{{sample.measurements." + key + "}}" for key in keys])
            for old, new in zip(source.tables[-1].rows[-2:], table.rows[-2:], strict=True):
                self.assertTrue(row_content(new) == row_content(old))
            self.assertIn("card.quarter", tokens)
            self.assertIn("card.year", tokens)
        else:
            self.assertEqual(row_content(doc.tables[0].rows[0]), ["Адрес: {{organization.address}}", ""])
            self.assertEqual(row_content(table.rows[2]), ["{{sample.date}}"])
            for key in ("card.methods", "card.findings", "card.conclusion", "card.references", "card.protocol_date",
                        "sample.fish_species", "sample.age", "sample.finding.parasite", "sample.finding.prevalence",
                        "sample.finding.intensity", "sample.finding.amplitude"):
                self.assertEqual(tokens.count(key), 1, key)

    def test_rejects_marker_in_static_label(self):
        path = templates.source_for(Path(os.environ["VNIRO_GOLDEN_DIR"]), "Приложение А.docx")
        doc = Document(path)
        doc.tables[0].cell(0, 1).paragraphs[0].add_run("{{card.unknown}}")
        with self.assertRaisesRegex(ValueError, "unexpected placeholder"):
            templates.template_bytes(saved(doc), "appendix_a")
