import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { renderDocx } from './render-docx'
import { previewSrcDoc } from '@/lib/preview-sanitize'

// The real docx-preview on a Word file whose lists use Symbol and Wingdings
// bullets (a Symbol dot, a Wingdings arrow, a Wingdings code with no Unicode
// twin known here), a numbered list, and two w:sym symbols: a Wingdings check
// mark and a Calibri one.
const SYMBOL_FONTS_DOCX = new Uint8Array(readFileSync(join(__dirname, '../../test/fixtures/symbol-fonts.docx')))

/** The declarations of the `:before` rule docx-preview writes for a list. */
function listMarker(doc: Document, num: number): string {
  const css = [...doc.querySelectorAll('style')].map(s => s.textContent).join('\n')
  const rule = new RegExp(`p\\.docx-num-${num}-0:before \\{([^}]*)\\}`).exec(css)
  if (!rule) throw new Error(`no list rule for ${num}`)
  return rule[1]
}

describe('renderDocx with Word symbol fonts', () => {
  it('draws their bullets and symbols as the Unicode characters they stand for', async () => {
    const doc = new DOMParser().parseFromString(previewSrcDoc(), 'text/html')
    await renderDocx(doc, SYMBOL_FONTS_DOCX)

    // Browsers have no glyph for a symbol font's private-use code points,
    // and drawing the Unicode character in that font is no better.
    expect(listMarker(doc, 1)).toContain('content: "•')
    expect(listMarker(doc, 1)).not.toContain('font-family')
    expect(listMarker(doc, 2)).toContain('content: "➢')
    // A bullet with no known character is still a bullet.
    expect(listMarker(doc, 3)).toContain('content: "•')
    expect(listMarker(doc, 4)).toContain('counter(docx-num-4-0, decimal)')

    expect(doc.body.textContent).toContain('✔ Done')
    expect(doc.body.textContent).toContain('✓ Kept')
    const css = [...doc.querySelectorAll('style')].map(s => s.textContent).join('')
    expect(css + doc.body.textContent).not.toMatch(/[-]/)
    const fonts = [...doc.body.querySelectorAll<HTMLElement>('span')].map(s => s.style.fontFamily).filter(Boolean)
    expect(fonts).toEqual(['Calibri'])
  })
})
