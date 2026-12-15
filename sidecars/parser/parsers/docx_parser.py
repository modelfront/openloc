"""DOCX parser using python-docx. Extracts paragraphs from body, tables, headers, and footers."""

from __future__ import annotations

import io
from collections.abc import Iterator
from dataclasses import dataclass, field

from docx import Document
from docx.text.paragraph import Paragraph

from parsers.docx_blocks import describe, write_joins
from parsers.docx_comments import comment_notes, paragraph_comment_ids
from parsers.docx_inline import paragraph_tags, write_translation


@dataclass
class Segment:
    key: str
    text: str
    position: int
    context: str  # "body", "table", "header", "footer"
    rich_text: str = ""  # XLIFF <g> tags for bold, italic and links; see docx_inline
    notes: list[str] = field(default_factory=list)  # the paragraph's Word comments
    block_container: str = ""  # see docx_blocks.Block
    block_style: str = ""
    block_prev: str = ""


def _paragraphs(doc) -> Iterator[tuple[Paragraph, str, str]]:
    """Every paragraph with text, with its context and container, in segment-key order.

    parse and reconstruct both walk this, so a key names the same paragraph in both.
    """
    def with_text(paras, ctx, container):
        for para in paras:
            if para.text.strip():
                yield para, ctx, container

    yield from with_text(doc.paragraphs, "body", "body")
    for t, table in enumerate(doc.tables):
        for r, row in enumerate(table.rows):
            for c, cell in enumerate(row.cells):
                yield from with_text(cell.paragraphs, "table", f"table:{t}:{r}:{c}")
    for n, section in enumerate(doc.sections):
        yield from with_text(section.header.paragraphs, "header", f"header:{n}")
        yield from with_text(section.footer.paragraphs, "footer", f"footer:{n}")


def _in_document_order(doc, paras: list) -> list:
    """paras sorted as they sit in the file: a table's cells between the body
    paragraphs around it, headers and footers last. The keys stay as
    _paragraphs numbers them, since imported files already depend on them."""
    body = {el: i for i, el in enumerate(doc.element.body.iterchildren())}
    end = len(body)

    def place(item) -> int:
        el = item[1]._p
        while el is not None and el not in body:
            el = el.getparent()
        return body.get(el, end)

    return sorted(paras, key=place)  # stable: a table keeps its cells' order


# The most notes one paragraph keeps, and their characters in all: the caps
# the backend stores (MaxNotes, MaxNotesRunes in internal/parser), kept here
# so a file with many comments cannot grow the response before they apply.
MAX_NOTES = 20
MAX_NOTES_CHARS = 4000


def _capped(notes: list[str]) -> list[str]:
    """The notes that fit MAX_NOTES and MAX_NOTES_CHARS, the last one cut short."""
    kept: list[str] = []
    left = MAX_NOTES_CHARS
    for note in notes[:MAX_NOTES]:
        if left <= 0:
            break
        kept.append(note[:left])
        left -= len(note)
    return kept


def parse(content: bytes) -> list[Segment]:
    """Extract translatable segments from a DOCX file."""
    doc = Document(io.BytesIO(content))
    notes = comment_notes(doc)
    order = {cid: i for i, cid in enumerate(notes)}  # replies follow their parent
    ids_by_story: dict[object, dict[object, list[str]]] = {}

    def para_notes(para: Paragraph) -> list[str]:
        if not notes:
            return []
        story = para._p.getroottree().getroot()  # w:document, w:hdr or w:ftr
        if story not in ids_by_story:
            ids_by_story[story] = paragraph_comment_ids(story, MAX_NOTES)
        ids = [cid for cid in ids_by_story[story].get(para._p, ()) if cid in notes]
        return _capped([notes[cid] for cid in sorted(ids, key=order.__getitem__)])

    paras = _in_document_order(
        doc, [(f"para:{pos}", para, ctx, container) for pos, (para, ctx, container) in enumerate(_paragraphs(doc))])
    blocks = describe((key, para, container) for key, para, _, container in paras)
    return [
        Segment(
            key=key,
            text=para.text.strip(),
            position=pos,
            context=ctx,
            rich_text=paragraph_tags(para).rich_text,
            notes=para_notes(para),
            block_container=blocks[key].container,
            block_style=blocks[key].style,
            block_prev=blocks[key].prev,
        )
        for pos, (key, para, ctx, _) in enumerate(paras)
    ]


def reconstruct(original: bytes, translations: dict[str, str], joins: list[dict] | None = None) -> bytes:
    """Rebuild a DOCX file with translations replacing original text.

    A translation may carry the rich text tags parse emits; write_translation
    turns them back into formatted runs and links. joins fold paragraphs into
    one; see docx_blocks.write_joins.
    """
    doc = Document(io.BytesIO(original))
    # Collect first: writing a translation must not shift the walk.
    targets = [(f"para:{pos}", para) for pos, (para, _, _) in enumerate(_paragraphs(doc))]
    write_joins(targets, translations, joins or [], write_translation)

    buf = io.BytesIO()
    doc.save(buf)
    return buf.getvalue()
