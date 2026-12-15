"""Paragraph facts for joins across paragraphs, and writing such a join back."""

import io

from docx import Document
from docx.enum.section import WD_SECTION

from parsers import docx_parser


def _save(doc) -> bytes:
    buf = io.BytesIO()
    doc.save(buf)
    return buf.getvalue()


def _ocr_doc() -> bytes:
    """A heading, a sentence broken over three body paragraphs (one empty line
    between), a table, a paragraph after it, and a cell with two paragraphs."""
    doc = Document()
    doc.add_heading("Report", level=1)  # para:0
    doc.add_paragraph("This is")  # para:1
    doc.add_paragraph("")
    doc.add_paragraph("another")  # para:2
    table = doc.add_table(rows=1, cols=2)
    doc.add_paragraph("test.")  # para:3
    table.cell(0, 0).paragraphs[0].text = "Left"  # para:4
    table.cell(0, 0).add_paragraph("cell")  # para:5
    table.cell(0, 1).paragraphs[0].text = "Right"  # para:6
    return _save(doc)


def test_parse_describes_each_paragraph():
    segs = {s.key: s for s in docx_parser.parse(_ocr_doc())}

    assert [segs[k].text for k in ("para:0", "para:1", "para:2", "para:3")] == [
        "Report", "This is", "another", "test.",
    ]
    assert segs["para:0"].block_style == "Heading1"
    assert segs["para:1"].block_style == segs["para:2"].block_style == "Normal"
    for k in ("para:0", "para:1", "para:2", "para:3"):
        assert segs[k].block_container == "body"

    assert segs["para:0"].block_prev == ""
    assert segs["para:1"].block_prev == "para:0"
    assert segs["para:2"].block_prev == "para:1", "an empty paragraph between does not count"
    assert segs["para:3"].block_prev == "", "a table between breaks the chain"

    assert segs["para:4"].block_container == segs["para:5"].block_container == "table:0:0:0"
    assert segs["para:6"].block_container == "table:0:0:1"
    assert segs["para:4"].block_prev == ""
    assert segs["para:5"].block_prev == "para:4"
    assert segs["para:6"].block_prev == ""


def test_parse_section_break_breaks_the_chain():
    doc = Document()
    doc.add_paragraph("Before")
    doc.add_section(WD_SECTION.NEW_PAGE)  # the paragraph before now carries the section break
    doc.add_paragraph("After")
    segs = docx_parser.parse(_save(doc))

    assert [s.text for s in segs] == ["Before", "After"]
    assert segs[1].block_prev == "", "removing 'Before' would drop its section break"


def test_parse_list_paragraph_style_differs_from_normal():
    doc = Document()
    doc.add_paragraph("Item", style="List Bullet")
    doc.add_paragraph("Text")
    segs = docx_parser.parse(_save(doc))

    assert segs[0].block_style != segs[1].block_style


def _body_texts(content: bytes) -> list[str]:
    return [p.text for p in Document(io.BytesIO(content)).paragraphs]


def test_reconstruct_join_removes_the_joined_paragraphs_and_empty_lines():
    joins = [{"into": "para:1", "from": ["para:2"]}]
    result = docx_parser.reconstruct(_ocr_doc(), {"para:1": "Esto es otro"}, joins)

    assert _body_texts(result) == ["Report", "Esto es otro", "test."]


def test_reconstruct_join_uses_the_joined_paragraphs_chips():
    doc = Document()
    doc.add_paragraph("This is")
    p = doc.add_paragraph()
    p.add_run("plain ")
    p.add_run("bold").bold = True
    content = _save(doc)
    segs = docx_parser.parse(content)
    assert segs[1].rich_text == 'plain <g id="1" ctype="bold">bold</g>'

    # para:0 has no chips, so para:1's chip 1 is chip 1 of the joined text.
    joins = [{"into": "para:0", "from": ["para:1"]}]
    result = docx_parser.reconstruct(
        content, {"para:0": 'Esto es <g id="1" ctype="bold">negrita</g>'}, joins
    )

    out = Document(io.BytesIO(result))
    assert [q.text for q in out.paragraphs] == ["Esto es negrita"]
    bold = [r.text for r in out.paragraphs[0].runs if r.bold]
    assert bold == ["negrita"]


def test_reconstruct_join_offsets_chip_ids_of_later_paragraphs():
    doc = Document()
    a = doc.add_paragraph()
    a.add_run("A ")
    a.add_run("one").italic = True
    b = doc.add_paragraph()
    b.add_run("B ")
    b.add_run("two").bold = True
    content = _save(doc)

    # para:0 has one chip, so para:1's chip 1 is chip 2 of the joined text.
    joins = [{"into": "para:0", "from": ["para:1"]}]
    translation = 'A <g id="1" ctype="italic">uno</g> B <g id="2" ctype="bold">dos</g>'
    result = docx_parser.reconstruct(content, {"para:0": translation}, joins)

    runs = Document(io.BytesIO(result)).paragraphs[0].runs
    assert [r.text for r in runs if r.italic] == ["uno"]
    assert [r.text for r in runs if r.bold] == ["dos"]


def test_reconstruct_join_keeps_a_comment_of_the_removed_paragraph():
    doc = Document()
    doc.add_paragraph("This is")
    p = doc.add_paragraph("another")
    doc.add_comment(p.runs, text="Check this", author="Ann")
    content = _save(doc)
    assert docx_parser.parse(content)[1].notes == ["Ann: Check this"]

    joins = [{"into": "para:0", "from": ["para:1"]}]
    result = docx_parser.reconstruct(content, {"para:0": "Esto es otro"}, joins)

    segs = docx_parser.parse(result)
    assert [s.text for s in segs] == ["Esto es otro"]
    assert segs[0].notes == ["Ann: Check this"]


def test_parse_text_paragraph_with_section_break_breaks_the_chain():
    import copy

    doc = Document()
    before = doc.add_paragraph("Before")
    before._p.get_or_add_pPr().append(copy.deepcopy(doc.sections[0]._sectPr))
    doc.add_paragraph("After")
    segs = docx_parser.parse(_save(doc))

    assert [s.text for s in segs] == ["Before", "After"]
    assert segs[1].block_prev == "", "a join would pull 'After' into the section before"


def _png() -> io.BytesIO:
    from PIL import Image

    buf = io.BytesIO()
    Image.new("RGB", (4, 4), "red").save(buf, format="PNG")
    buf.seek(0)
    return buf


def test_parse_picture_or_page_break_between_breaks_the_chain():
    from docx.enum.text import WD_BREAK

    doc = Document()
    doc.add_paragraph("This is")
    doc.add_paragraph().add_run().add_picture(_png())
    doc.add_paragraph("another")
    doc.add_paragraph().add_run().add_break(WD_BREAK.PAGE)
    doc.add_paragraph("test.")
    segs = docx_parser.parse(_save(doc))

    assert [s.text for s in segs] == ["This is", "another", "test."]
    assert segs[1].block_prev == "", "joining would delete the picture"
    assert segs[2].block_prev == "", "joining would delete the page break"


def test_reconstruct_join_keeps_a_picture_before_the_removed_paragraph():
    """write_joins takes the joins as given: a picture between the joined
    paragraphs stays even when a join reaches it."""
    doc = Document()
    doc.add_paragraph("This is")
    doc.add_paragraph().add_run().add_picture(_png())
    doc.add_paragraph("another")
    doc.add_paragraph("test.")
    content = _save(doc)

    joins = [{"into": "para:0", "from": ["para:1"]}]
    result = docx_parser.reconstruct(content, {"para:0": "Das ist ein weiterer"}, joins)

    out = Document(io.BytesIO(result))
    assert [p.text for p in out.paragraphs] == ["Das ist ein weiterer", "", "test."]
    assert len(out.inline_shapes) == 1


def test_parse_empty_paragraph_with_page_break_or_number_breaks_the_chain():
    doc = Document()
    doc.add_paragraph("This is")
    doc.add_paragraph().paragraph_format.page_break_before = True
    doc.add_paragraph("another")
    doc.add_paragraph("", style="List Number")
    doc.add_paragraph("test.")
    segs = docx_parser.parse(_save(doc))

    assert [s.text for s in segs] == ["This is", "another", "test."]
    assert segs[1].block_prev == "", "joining would delete the page break"
    assert segs[2].block_prev == "", "joining would delete the list number"


def test_parse_empty_paragraph_with_its_own_number_breaks_the_chain():
    from docx.oxml import OxmlElement
    from docx.oxml.ns import qn

    doc = Document()
    doc.add_paragraph("This is")
    numbered = doc.add_paragraph()  # same style as its neighbours, numbered directly
    num_pr = OxmlElement("w:numPr")
    for tag, val in (("w:ilvl", "0"), ("w:numId", "1")):
        el = OxmlElement(tag)
        el.set(qn("w:val"), val)
        num_pr.append(el)
    numbered._p.get_or_add_pPr().append(num_pr)
    doc.add_paragraph("another")
    segs = docx_parser.parse(_save(doc))

    assert [s.text for s in segs] == ["This is", "another"]
    assert segs[1].block_prev == "", "joining would delete the list number"


def test_parse_empty_paragraph_with_a_border_breaks_the_chain():
    from docx.oxml import OxmlElement
    from docx.oxml.ns import qn

    doc = Document()
    doc.add_paragraph("This is")
    rule = doc.add_paragraph()  # an empty paragraph that draws a horizontal rule
    border, bottom = OxmlElement("w:pBdr"), OxmlElement("w:bottom")
    bottom.set(qn("w:val"), "single")
    border.append(bottom)
    rule._p.get_or_add_pPr().append(border)
    doc.add_paragraph("another")
    segs = docx_parser.parse(_save(doc))

    assert segs[1].block_prev == "", "joining would delete the rule"


def test_parse_empty_paragraph_with_spacing_only_still_chains():
    doc = Document()
    doc.add_paragraph("This is")
    gap = doc.add_paragraph()
    gap.paragraph_format.space_after = 0
    gap.paragraph_format.keep_with_next = True
    doc.add_paragraph("another")
    segs = docx_parser.parse(_save(doc))

    assert segs[1].block_prev == "para:0"


def test_parse_empty_right_to_left_paragraph_still_chains():
    """Right-to-left, East Asian and HTML-converted files set layout properties
    on every paragraph; on an empty one they show nothing."""
    from docx.oxml import OxmlElement

    doc = Document()
    doc.add_paragraph("This is")
    gap = doc.add_paragraph()
    ppr = gap._p.get_or_add_pPr()
    for tag in ("w:bidi", "w:kinsoku", "w:wordWrap", "w:overflowPunct", "w:topLinePunct"):
        ppr.append(OxmlElement(tag))
    doc.add_paragraph("another")
    segs = docx_parser.parse(_save(doc))

    assert segs[1].block_prev == "para:0"


def test_parse_lists_table_cells_where_the_table_sits():
    # A table's cells come in the editor between the paragraphs around it,
    # so rows that look like neighbours are neighbours in the file; the keys
    # stay in their own order, which files already imported depend on.
    doc = Document(io.BytesIO(_ocr_doc()))
    doc.sections[0].header.paragraphs[0].text = "Head"  # para:7
    doc.sections[0].footer.paragraphs[0].text = "Foot"  # para:8
    segs = docx_parser.parse(_save(doc))

    assert [(s.key, s.text) for s in segs] == [
        ("para:0", "Report"), ("para:1", "This is"), ("para:2", "another"),
        ("para:4", "Left"), ("para:5", "cell"), ("para:6", "Right"),
        ("para:3", "test."), ("para:7", "Head"), ("para:8", "Foot"),
    ]
    assert [s.position for s in segs] == list(range(len(segs)))
