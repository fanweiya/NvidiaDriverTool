# -*- coding: utf-8 -*-
"""Generate Chinese & English user manuals for NvidiaDriverTool v1.0."""
import docx
from docx.shared import Pt, Cm, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

ACCENT = RGBColor(0x1F, 0x4E, 0x79)
GREY = RGBColor(0x59, 0x59, 0x59)


def set_font(run, name_cn=None, name_en="Calibri", size=None, bold=None, color=None):
    run.font.name = name_en
    r = run._element
    rPr = r.get_or_add_rPr()
    rFonts = rPr.find(qn('w:rFonts'))
    if rFonts is None:
        rFonts = OxmlElement('w:rFonts')
        rPr.append(rFonts)
    rFonts.set(qn('w:ascii'), name_en)
    rFonts.set(qn('w:hAnsi'), name_en)
    if name_cn:
        rFonts.set(qn('w:eastAsia'), name_cn)
    if size:
        run.font.size = Pt(size)
    if bold is not None:
        run.font.bold = bold
    if color is not None:
        run.font.color.rgb = color


def base_doc(cn):
    doc = docx.Document()
    # page margins
    for s in doc.sections:
        s.top_margin = Cm(2.2)
        s.bottom_margin = Cm(2.2)
        s.left_margin = Cm(2.5)
        s.right_margin = Cm(2.5)
    # default Normal font
    st = doc.styles['Normal']
    st.font.name = 'Calibri'
    st.font.size = Pt(11)
    rpr = st.element.get_or_add_rPr()
    rf = OxmlElement('w:rFonts')
    rf.set(qn('w:ascii'), 'Calibri')
    rf.set(qn('w:hAnsi'), 'Calibri')
    if cn:
        rf.set(qn('w:eastAsia'), '微软雅黑')
    rpr.append(rf)
    return doc


def title_block(doc, lines, cn):
    """Centered title lines (kept for compatibility)."""
    for i, (txt, size, bold, color) in enumerate(lines):
        p = doc.add_paragraph()
        p.alignment = WD_ALIGN_PARAGRAPH.CENTER
        p.paragraph_format.space_after = Pt(6)
        r = p.add_run(txt)
        set_font(r, name_cn='微软雅黑' if cn else None, size=size, bold=bold, color=color)
    doc.add_paragraph()


def _blank(doc, n=1, size=11):
    for _ in range(n):
        p = doc.add_paragraph()
        p.paragraph_format.space_after = Pt(0)
        r = p.add_run('')
        r.font.size = Pt(size)


def cover_page(doc, title, subtitle, meta_lines, cn):
    """Build a standalone cover page with a logo band, big title and a page break."""
    _blank(doc, 5)
    # accent rule above title
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    pPr = p._p.get_or_add_pPr()
    pbdr = OxmlElement('w:pBdr')
    bottom = OxmlElement('w:bottom')
    bottom.set(qn('w:val'), 'single'); bottom.set(qn('w:sz'), '18')
    bottom.set(qn('w:space'), '1'); bottom.set(qn('w:color'), '1F4E79')
    pbdr.append(bottom); pPr.append(pbdr)

    p = doc.add_paragraph(); p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_before = Pt(18); p.paragraph_format.space_after = Pt(4)
    r = p.add_run(title); set_font(r, name_cn='微软雅黑' if cn else None, size=26, bold=True, color=ACCENT)

    p = doc.add_paragraph(); p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_after = Pt(10)
    r = p.add_run(subtitle); set_font(r, name_cn='微软雅黑' if cn else None, size=20, bold=True, color=RGBColor(0x2E,0x74,0xB5))

    p = doc.add_paragraph(); p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    pPr = p._p.get_or_add_pPr(); pbdr = OxmlElement('w:pBdr')
    bottom = OxmlElement('w:bottom')
    bottom.set(qn('w:val'), 'single'); bottom.set(qn('w:sz'), '18')
    bottom.set(qn('w:space'), '1'); bottom.set(qn('w:color'), '1F4E79')
    pbdr.append(bottom); pPr.append(pbdr)

    _blank(doc, 6)
    for txt in meta_lines:
        p = doc.add_paragraph(); p.alignment = WD_ALIGN_PARAGRAPH.CENTER
        p.paragraph_format.space_after = Pt(6)
        r = p.add_run(txt); set_font(r, name_cn='微软雅黑' if cn else None, size=12, color=GREY)

    # page break
    br = doc.add_paragraph()
    run = br.add_run()
    brEl = OxmlElement('w:br'); brEl.set(qn('w:type'), 'page')
    run._r.append(brEl)


def h1(doc, text, cn):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(14)
    p.paragraph_format.space_after = Pt(6)
    r = p.add_run(text)
    set_font(r, name_cn='微软雅黑' if cn else None, size=15, bold=True, color=ACCENT)
    # bottom border
    pPr = p._p.get_or_add_pPr()
    pbdr = OxmlElement('w:pBdr')
    bottom = OxmlElement('w:bottom')
    bottom.set(qn('w:val'), 'single')
    bottom.set(qn('w:sz'), '6')
    bottom.set(qn('w:space'), '2')
    bottom.set(qn('w:color'), '1F4E79')
    pbdr.append(bottom)
    pPr.append(pbdr)


def h2(doc, text, cn):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(8)
    p.paragraph_format.space_after = Pt(4)
    r = p.add_run(text)
    set_font(r, name_cn='微软雅黑' if cn else None, size=12.5, bold=True, color=RGBColor(0x2E, 0x74, 0xB5))


def body(doc, text, cn, style=None, bold=False, color=None):
    p = doc.add_paragraph(style=style) if style else doc.add_paragraph()
    r = p.add_run(text)
    set_font(r, name_cn='微软雅黑' if cn else None, size=11, bold=bold, color=color)
    return p


def mono(doc, text, cn):
    p = doc.add_paragraph()
    p.paragraph_format.left_indent = Cm(0.75)
    p.paragraph_format.space_after = Pt(2)
    r = p.add_run(text)
    set_font(r, name_en='Consolas', size=10.5, color=RGBColor(0x20, 0x20, 0x20))
    shd = OxmlElement('w:shd')
    shd.set(qn('w:val'), 'clear')
    shd.set(qn('w:fill'), 'F2F2F2')
    p._p.get_or_add_pPr().append(shd)


def note(doc, text, cn):
    p = doc.add_paragraph()
    p.paragraph_format.space_after = Pt(4)
    r0 = p.add_run('▎')
    set_font(r0, name_cn='微软雅黑' if cn else None, color=RGBColor(0xE0, 0x8E, 0x0B), bold=True)
    r = p.add_run(text)
    set_font(r, name_cn='微软雅黑' if cn else None, size=10.5, color=GREY)


def shade_cell(cell, hexcolor):
    tcPr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement('w:shd')
    shd.set(qn('w:val'), 'clear')
    shd.set(qn('w:fill'), hexcolor)
    tcPr.append(shd)


def make_table(doc, headers, rows, cn, widths=None):
    t = doc.add_table(rows=1, cols=len(headers))
    t.style = 'Table Grid'
    t.alignment = WD_TABLE_ALIGNMENT.CENTER
    hdr = t.rows[0].cells
    for i, htext in enumerate(headers):
        hdr[i].text = ''
        p = hdr[i].paragraphs[0]
        r = p.add_run(htext)
        set_font(r, name_cn='微软雅黑' if cn else None, size=10.5, bold=True, color=RGBColor(0xFF, 0xFF, 0xFF))
        shade_cell(hdr[i], '1F4E79')
    for ri, row in enumerate(rows):
        cells = t.add_row().cells
        for ci, val in enumerate(row):
            cells[ci].text = ''
            p = cells[ci].paragraphs[0]
            r = p.add_run(val)
            set_font(r, name_cn='微软雅黑' if cn else None, size=10.5)
            if ri % 2 == 1:
                shade_cell(cells[ci], 'EAF1F8')
    if widths:
        for ci, w in enumerate(widths):
            t.columns[ci].width = Cm(w)
            for row in t.rows:
                row.cells[ci].width = Cm(w)
    doc.add_paragraph()
    return t


def add_picture_center(doc, img, width_cm, caption, cn):
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.add_run().add_picture(img, width=Cm(width_cm))
    cap = doc.add_paragraph()
    cap.alignment = WD_ALIGN_PARAGRAPH.CENTER
    r = cap.add_run(caption)
    set_font(r, name_cn='微软雅黑' if cn else None, size=9.5, color=GREY)


def finalize_manual(doc, cn):
    """Apply semantic headings and prevent orphaned headings and split rows."""
    from docx.enum.table import WD_CELL_VERTICAL_ALIGNMENT
    for style in doc.styles:
        for border in style.element.xpath('./w:pPr/w:pBdr'):
            border.getparent().remove(border)
    for p in doc.paragraphs:
        size = max([r.font.size.pt for r in p.runs if r.font.size], default=0)
        style = {26: 'Title', 20: 'Subtitle', 15: 'Heading 1', 12.5: 'Heading 2'}.get(size)
        if style:
            p.style = style
            p.paragraph_format.keep_with_next = True
            for r in p.runs:
                r.font.color.rgb = RGBColor(0, 0, 0)
        if p.text.startswith(('Q：', 'Q:')) or p._p.xpath('.//w:drawing'):
            p.paragraph_format.keep_with_next = True
        following = p._p.getnext()
        if following is not None and following.xpath('./w:pPr/w:shd'):
            p.paragraph_format.keep_with_next = True
        if p.text in ('参考资料 Microsoft Learn', 'References Microsoft Learn'):
            p.paragraph_format.keep_with_next = True
        if p._p.xpath('.//w:drawing'):
            previous = p._p.getprevious()
            if previous is not None and previous.tag == qn('w:p'):
                from docx.text.paragraph import Paragraph
                Paragraph(previous, p._parent).paragraph_format.keep_with_next = True
        for r in p.runs:
            if r.text == '▎':
                r.text = ''
        for border in p._p.xpath('./w:pPr/w:pBdr'):
            border.getparent().remove(border)
    for table in doc.tables:
        table.autofit = False
        borders = OxmlElement('w:tblBorders')
        for edge in ('top', 'left', 'bottom', 'right', 'insideH', 'insideV'):
            border = OxmlElement('w:' + edge)
            for key, value in [('val', 'single'), ('sz', '4'), ('color', 'D9D9D9')]:
                border.set(qn('w:' + key), value)
            borders.append(border)
        table._tbl.tblPr.append(borders)
        table.rows[0]._tr.get_or_add_trPr().append(OxmlElement('w:tblHeader'))
        for cell in table.rows[0].cells:
            for p in cell.paragraphs:
                p.paragraph_format.keep_with_next = True
        for row in table.rows:
            row._tr.get_or_add_trPr().append(OxmlElement('w:cantSplit'))
            for cell in row.cells:
                cell.vertical_alignment = WD_CELL_VERTICAL_ALIGNMENT.CENTER
                for p in cell.paragraphs:
                    p.paragraph_format.space_before = Pt(3)
                    p.paragraph_format.space_after = Pt(3)
