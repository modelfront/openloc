/**
 * Word's symbol fonts (Symbol, Wingdings) store a character as its code in
 * the font, written in the private-use range U+F020–U+F0FF. Word draws it
 * with the font's own glyph; a browser has no glyph for that code point and
 * draws an empty box. Before docx-preview renders, the characters lists and
 * w:sym symbols use are swapped for the Unicode characters they stand for,
 * drawn in the paragraph's font.
 */

/** Unicode for a symbol font's codes, by font, keyed by the code in the font (0x20–0xFF). */
const SYMBOL_FONT_CHARS: Record<string, Record<number, string>> = {
  symbol: {
    0x2d: '−', 0xa3: '≤', 0xa5: '∞', 0xa7: '♣', 0xa8: '♦', 0xa9: '♥', 0xaa: '♠',
    0xac: '←', 0xad: '↑', 0xae: '→', 0xaf: '↓', 0xb0: '°', 0xb1: '±', 0xb3: '≥',
    0xb4: '×', 0xb7: '•', 0xb8: '÷', 0xb9: '≠', 0xbb: '≈', 0xd6: '√', 0xd8: '¬',
    0xde: '⇒', 0xe0: '◊',
  },
  wingdings: {
    0x6c: '●', 0x6e: '■', 0x71: '❑', 0x75: '◆', 0x76: '❖', 0xa1: '○', 0xa7: '▪',
    0xa8: '◻', 0xd8: '➢', 0xfc: '✔',
  },
}

const PRIVATE_USE = /[-]/g

/** The symbol font a CSS font list starts with, or undefined. */
function symbolFont(fontFamily: string | undefined): Record<number, string> | undefined {
  const first = fontFamily?.split(',')[0].trim().replace(/^['"]|['"]$/g, '').toLowerCase()
  return first === undefined ? undefined : SYMBOL_FONT_CHARS[first]
}

/** The parts of docx-preview's parsed document this reads. */
interface WordNumberingLevel {
  format?: string
  levelText?: string
  rStyle: Record<string, string>
}

interface WordElement {
  type: string
  children?: WordElement[]
  font?: string
  char?: number
  text?: string
}

export interface WordDocumentModel {
  numberingPart?: { domNumberings: WordNumberingLevel[] }
  parts: { body?: WordElement; rootElement?: WordElement; notes?: WordElement[] }[]
}

function fixListMarker(level: WordNumberingLevel): void {
  const chars = symbolFont(level.rStyle['font-family'])
  if (!chars || !level.levelText || !level.levelText.match(PRIVATE_USE)) return
  // A bullet with an unknown code is still drawn as a bullet.
  const unknown = level.format === 'bullet' ? '•' : undefined
  level.levelText = level.levelText.replace(PRIVATE_USE, c => chars[c.charCodeAt(0) - 0xf000] ?? unknown ?? c)
  delete level.rStyle['font-family']
}

/** Turns a w:sym in a symbol font into plain text, when its character is known. */
function fixSymbol(el: WordElement): void {
  const chars = symbolFont(el.font)
  if (!chars || el.char === undefined || el.char < 0xf020 || el.char > 0xf0ff) return
  const text = chars[el.char - 0xf000]
  if (text === undefined) return
  el.type = 'text'
  el.text = text
  delete el.font
  delete el.char
}

function walk(el: WordElement | undefined): void {
  if (!el) return
  if (el.type === 'symbol') fixSymbol(el)
  // Only `children`: elements also point at their parent.
  el.children?.forEach(walk)
}

/** Rewrites a parsed Word document's symbol-font characters in place. */
export function replaceSymbolFontChars(doc: WordDocumentModel): void {
  doc.numberingPart?.domNumberings.forEach(fixListMarker)
  for (const part of doc.parts) {
    walk(part.body)
    walk(part.rootElement)
    part.notes?.forEach(walk)
  }
}
