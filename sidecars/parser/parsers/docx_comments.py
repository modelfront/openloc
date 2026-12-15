"""Word comments: which comments touch a paragraph, and keeping their anchors on export.

A comment is anchored by w:commentRangeStart / w:commentRangeEnd around the
commented text and a run holding w:commentReference after the end. A range may
start in one paragraph and end several paragraphs later; it touches each of
them. A Word reply is its own comment with its own anchors at its parent's spot.
"""

from __future__ import annotations

from docx.opc.constants import RELATIONSHIP_TYPE as RT
from docx.oxml.ns import qn
from docx.text.paragraph import Paragraph

_START = qn("w:commentRangeStart")
_END = qn("w:commentRangeEnd")
_REF = qn("w:commentReference")
_ID = qn("w:id")


def comment_notes(doc) -> dict[str, str]:
    """Each comment's note by comment id, in comments-part order: "Author: text".

    No author gives the text alone; a comment with no text gives no note.
    """
    try:
        doc.part.part_related_by(RT.COMMENTS)
    except KeyError:
        return {}  # no comments part; doc.comments would add an empty one
    notes: dict[str, str] = {}
    for comment in doc.comments:
        text = comment.text.strip()
        if not text:
            continue
        author = (comment.author or "").strip()
        notes[str(comment.comment_id)] = f"{author}: {text}" if author else text
    return notes


def paragraph_comment_ids(story, limit: int) -> dict[object, list[str]]:
    """The comment ids touching each w:p of a story (body, header or footer), by element.

    A paragraph gets the ranges open when it starts plus every comment mark in
    it, at most limit of them: a file can leave any number of ranges open, and
    each later paragraph would otherwise copy them all.
    """
    open_ids: dict[str, None] = {}  # ordered, with O(1) removal
    by_p: dict[object, list[str]] = {}
    for p in story.iter(qn("w:p")):
        ids: dict[str, None] = {}
        for cid in open_ids:
            if len(ids) >= limit:
                break
            ids[cid] = None
        for el in p.iter(_START, _END, _REF):
            cid = el.get(_ID)
            if cid is None:
                continue
            if len(ids) < limit:
                ids.setdefault(cid, None)
            if el.tag == _START:
                open_ids.setdefault(cid, None)
            elif el.tag == _END:
                open_ids.pop(cid, None)
        if ids:
            by_p[p] = list(ids)
    return by_p


def detach_comment_marks(para: Paragraph) -> tuple[list, list]:
    """Remove a paragraph's comment marks so its runs can be rewritten.

    Returns (range starts, range ends and reference runs) in document order;
    put the first before the new runs and the second after them.
    """
    before, after = [], []
    for el in list(para._p.iter(_START, _END, _REF)):
        if el.tag == _REF:
            el = el.getparent()  # the w:r holding the reference
            if any(t.text for t in el.iter(qn("w:t"))):
                continue  # a run with text is content, rewritten with the rest
        (before if el.tag == _START else after).append(el)
        el.getparent().remove(el)
    return before, after
