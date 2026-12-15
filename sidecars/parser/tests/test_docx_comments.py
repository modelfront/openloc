"""DOCX comments: notes on parse, anchors kept on reconstruct."""

from __future__ import annotations

import io

from docx import Document
from docx.oxml.ns import qn
from fastapi.testclient import TestClient

from app import app
from parsers import docx_parser


def _save(doc) -> bytes:
    buf = io.BytesIO()
    doc.save(buf)
    return buf.getvalue()


def _commented_docx() -> bytes:
    """Comments in the body, a table cell and a header.

    A Word reply is its own comment anchored where its parent is, so the reply
    here is a second comment on the same run.
    """
    doc = Document()
    intro = doc.add_paragraph("Welcome to the product.")
    doc.add_comment(intro.runs, "Use the short product name.", author="Ana", initials="A")
    doc.add_comment(intro.runs, "Agreed, see the style guide.", author="Ben", initials="B")
    doc.add_paragraph("A paragraph with no comment.")

    # One comment spanning three paragraphs.
    first = doc.add_paragraph("Step one.")
    doc.add_paragraph("Step two.")
    last = doc.add_paragraph("Step three.")
    doc.add_comment([first.runs[0], last.runs[0]], "Keep these as a list.", author="Ana")

    nameless = doc.add_paragraph("Comment without an author.")
    doc.add_comment(nameless.runs, "Check the units.")
    blank = doc.add_paragraph("Comment with no text.")
    doc.add_comment(blank.runs, "  ", author="Ana")

    cell = doc.add_table(rows=1, cols=1).cell(0, 0).paragraphs[0]
    cell.add_run("Price per unit")
    doc.add_comment(cell.runs, "Currency is euro.", author="Cy")

    header = doc.sections[0].header.paragraphs[0]
    header.add_run("Company handbook")
    doc.add_comment(header.runs, "Do not translate the title.", author="Ana")
    return _save(doc)


def _notes_by_text(content: bytes) -> dict[str, list[str]]:
    return {s.text: s.notes for s in docx_parser.parse(content)}


def test_parse_attaches_comments_as_notes():
    notes = _notes_by_text(_commented_docx())

    assert notes["Welcome to the product."] == [
        "Ana: Use the short product name.",
        "Ben: Agreed, see the style guide.",
    ]
    assert notes["A paragraph with no comment."] == []
    assert notes["Comment without an author."] == ["Check the units."]
    assert notes["Comment with no text."] == []
    assert notes["Price per unit"] == ["Cy: Currency is euro."]
    assert notes["Company handbook"] == ["Ana: Do not translate the title."]


def test_comment_range_over_several_paragraphs_attaches_to_each():
    notes = _notes_by_text(_commented_docx())

    for text in ("Step one.", "Step two.", "Step three."):
        assert notes[text] == ["Ana: Keep these as a list."], text


def test_parse_without_comments_part():
    doc = Document()
    doc.add_paragraph("Plain text.")
    assert _notes_by_text(_save(doc)) == {"Plain text.": []}


def test_parse_endpoint_returns_notes():
    client = TestClient(app)
    resp = client.post("/parse/docx", files={"file": ("c.docx", _commented_docx())})
    assert resp.status_code == 200
    by_text = {s["text"]: s["notes"] for s in resp.json()["segments"]}
    assert by_text["Price per unit"] == ["Cy: Currency is euro."]
    assert by_text["A paragraph with no comment."] == []


def _anchors(para) -> list[str]:
    """The paragraph's children as a short list: comment marks and run text."""
    out = []
    for child in para._p:
        if child.tag == qn("w:commentRangeStart"):
            out.append(f"start:{child.get(qn('w:id'))}")
        elif child.tag == qn("w:commentRangeEnd"):
            out.append(f"end:{child.get(qn('w:id'))}")
        elif child.tag == qn("w:r"):
            ref = child.find(qn("w:commentReference"))
            if ref is not None:
                out.append(f"ref:{ref.get(qn('w:id'))}")
            elif "".join(t.text or "" for t in child.iter(qn("w:t"))):
                out.append("text")
    return out


def test_reconstruct_keeps_comment_anchored_around_translation():
    original = _commented_docx()
    keys = {s.text: s.key for s in docx_parser.parse(original)}
    out = docx_parser.reconstruct(original, {
        keys["Welcome to the product."]: "Willkommen beim Produkt.",
        keys["Step one."]: "Schritt eins.",
        keys["Step three."]: "Schritt drei.",
        keys["Price per unit"]: "Preis pro Einheit",
        keys["Company handbook"]: "Firmenhandbuch",
    })

    doc = Document(io.BytesIO(out))
    welcome = next(p for p in doc.paragraphs if p.text == "Willkommen beim Produkt.")
    assert _anchors(welcome) == ["start:0", "start:1", "text", "end:0", "ref:0", "end:1", "ref:1"]

    step_one = next(p for p in doc.paragraphs if p.text == "Schritt eins.")
    step_three = next(p for p in doc.paragraphs if p.text == "Schritt drei.")
    assert _anchors(step_one) == ["start:2", "text"]
    assert _anchors(step_three) == ["text", "end:2", "ref:2"]

    # Parsed again, every translated paragraph still carries its comments.
    notes = _notes_by_text(out)
    assert notes["Willkommen beim Produkt."] == [
        "Ana: Use the short product name.",
        "Ben: Agreed, see the style guide.",
    ]
    for text in ("Schritt eins.", "Step two.", "Schritt drei."):
        assert notes[text] == ["Ana: Keep these as a list."], text
    assert notes["Preis pro Einheit"] == ["Cy: Currency is euro."]
    assert notes["Firmenhandbuch"] == ["Ana: Do not translate the title."]


def test_notes_are_capped_per_paragraph():
    """Many comments, or ranges that never close, cost a paragraph at most the cap."""
    doc = Document()
    busy = doc.add_paragraph("Busy paragraph.")
    for i in range(docx_parser.MAX_NOTES * 2):
        doc.add_comment(busy.runs, f"Remark {i}", author="Ana")
    opener = doc.add_paragraph("Opens ranges.")
    for i in range(docx_parser.MAX_NOTES * 2):
        doc.add_comment(opener.runs, f"Open {i}", author="Ben")
    for end in list(opener._p.iter(qn("w:commentRangeEnd"))):
        end.getparent().remove(end)
    for i in range(5):
        doc.add_paragraph(f"Later {i}.")
    for text, notes in _notes_by_text(_save(doc)).items():
        assert len(notes) <= docx_parser.MAX_NOTES, f"{text!r} has {len(notes)} notes"
    assert len(_notes_by_text(_save(doc))["Later 4."]) == docx_parser.MAX_NOTES


def test_notes_are_capped_in_characters():
    """A paragraph keeps MAX_NOTES_CHARS of note text in all, the last note cut short."""
    doc = Document()
    para = doc.add_paragraph("Long remarks.")
    for i in range(3):
        doc.add_comment(para.runs, str(i) * 1500, author="")
    notes = _notes_by_text(_save(doc))["Long remarks."]
    assert notes == ["0" * 1500, "1" * 1500, "2" * (docx_parser.MAX_NOTES_CHARS - 3000)]
