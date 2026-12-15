"""What a join across paragraphs needs: where each paragraph sits, and writing such a join back.

The backend decides whether two paragraphs may be joined from three facts per
paragraph: its container (the body, one table cell, one header or footer), its
style, and the paragraph right before it in that container. Writing a join puts
the joined text into the first paragraph and removes the others, with the empty
paragraphs between them, so the file keeps no empty line.
"""

from __future__ import annotations

from collections.abc import Iterable
from dataclasses import dataclass

from docx.oxml.ns import qn
from docx.text.paragraph import Paragraph

from parsers.docx_comments import detach_comment_marks

_P = qn("w:p")
_SECT_PR = qn("w:sectPr")
_NUM_PR = qn("w:numPr")
# Body-level marks that may sit between two paragraphs without separating them.
_TRANSPARENT = {
    qn("w:bookmarkStart"), qn("w:bookmarkEnd"),
    qn("w:commentRangeStart"), qn("w:commentRangeEnd"), qn("w:proofErr"),
}
_P_PR = qn("w:pPr")
_R = qn("w:r")
_T = qn("w:t")
# What a run of an empty paragraph may hold: anything else (a picture, a
# break, a field, an object) is content a join must not remove.
_BLANK_RUN_CHILDREN = {qn("w:rPr"), _T, qn("w:commentReference"), qn("w:lastRenderedPageBreak")}
# Paragraph properties that show nothing on an empty paragraph. Any other
# (a list number, a page break, a border, shading, a frame) is something a
# reader sees, so such a paragraph is not blank. An allowlist, so a property
# added later stops a join rather than being deleted by one.
_INVISIBLE_P_PR = {
    qn(f"w:{tag}") for tag in (
        "pStyle", "spacing", "jc", "ind", "rPr", "keepNext", "keepLines",
        "widowControl", "contextualSpacing", "snapToGrid", "suppressAutoHyphens",
        "adjustRightInd", "autoSpaceDE", "autoSpaceDN", "textAlignment", "outlineLvl",
        "bidi", "tabs", "wordWrap", "kinsoku", "overflowPunct", "topLinePunct",
        "textDirection", "mirrorIndents", "divId", "cnfStyle",
    )
}


@dataclass
class Block:
    container: str  # "body", "table:<t>:<r>:<c>", "header:<n>", "footer:<n>"
    style: str  # the style id, with "+num" for a numbered paragraph
    prev: str  # key of the paragraph right before this one in its container, or ""


def _blank(p) -> bool:
    """Whether paragraph p holds nothing a reader sees: no text, no picture,
    no break, no field, no list number or page break of its own. Only such a
    paragraph may sit between two joined ones."""
    for child in p:
        if child.tag == _P_PR:
            if any(item.tag not in _INVISIBLE_P_PR for item in child):
                return False
            continue
        if child.tag in _TRANSPARENT:
            continue
        if child.tag != _R:
            return False
        for item in child:
            if item.tag not in _BLANK_RUN_CHILDREN or (item.tag == _T and (item.text or "").strip()):
                return False
    return True


def _section_break(p) -> bool:
    ppr = p.pPr
    return ppr is not None and ppr.find(_SECT_PR) is not None


def _style(para: Paragraph) -> str:
    try:
        style = para.style.style_id if para.style is not None else ""
    except (KeyError, ValueError):
        style = ""
    ppr = para._p.pPr
    if ppr is not None and ppr.find(_NUM_PR) is not None:
        style += "+num"
    return style


def _style_id(p) -> str | None:
    ppr = p.pPr
    return ppr.pStyle.val if ppr is not None and ppr.pStyle is not None else None


def _prev_key(p, keys: dict[object, str]) -> str:
    """The key of the text paragraph right before p, or "" when anything else
    (a table, a section break, a content control, a paragraph holding a
    picture or a break, an empty paragraph of another style, which may number
    it) sits between them."""
    if _section_break(p):
        return ""  # removing p would drop its section break
    el = p.getprevious()
    while el is not None:
        if el.tag in _TRANSPARENT:
            el = el.getprevious()
            continue
        if el.tag != _P or _section_break(el):
            return ""  # a section break ends a section: never join across it
        if el in keys:
            return keys[el]
        if not _blank(el) or _style_id(el) != _style_id(p):
            return ""
        el = el.getprevious()
    return ""


def describe(paragraphs: Iterable[tuple[str, Paragraph, str]]) -> dict[str, Block]:
    """Each paragraph's Block by key, from (key, paragraph, container) in key order."""
    items = list(paragraphs)
    keys = {para._p: key for key, para, _ in items}
    return {
        key: Block(container, _style(para), _prev_key(para._p, keys))
        for key, para, container in items
    }


def _empty_paragraphs_before(p) -> list:
    """The blank paragraphs right before p, up to the first one that is not."""
    out = []
    el = p.getprevious()
    while el is not None and (el.tag in _TRANSPARENT or el.tag == _P):
        if el.tag == _P:
            if not _blank(el) or _section_break(el):
                break
            out.append(el)
        el = el.getprevious()
    return out


def write_joins(
    targets: list[tuple[str, Paragraph]],
    translations: dict[str, str],
    joins: list[dict],
    write,
) -> None:
    """Write every translation, folding each join's paragraphs into its first.

    A join is {"into": key, "from": [keys]}: the translation of "into" carries
    the chips of "from" too, and the paragraphs in "from" go, with the empty
    paragraphs before each of them. A join whose "into" has
    no translation is skipped. write is write_translation.
    """
    by_key = dict(targets)
    merged: dict[str, list[Paragraph]] = {}
    for j in joins:
        into = j.get("into", "")
        if into not in by_key or into not in translations:
            continue
        merged[into] = [by_key[k] for k in j.get("from", []) if k in by_key]

    # Detach the marks before any write: write reads the merged paragraphs' runs.
    marks: dict[str, tuple[list, list]] = {}
    gone: list = []
    for into, paras in merged.items():
        starts, ends = [], []
        for para in paras:
            for p in [*reversed(_empty_paragraphs_before(para._p)), para._p]:
                s, e = detach_comment_marks(Paragraph(p, para._parent))
                starts += s
                ends += e
                gone.append(p)
        marks[into] = (starts, ends)

    gone_set = set(gone)
    for key, para in targets:
        if key in translations and para._p not in gone_set:
            write(para, translations[key], merged.get(key, ()), marks.get(key, ([], [])))
    for p in gone:
        if p.getparent() is not None:
            p.getparent().remove(p)
