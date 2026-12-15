/**
 * How ¶ (hidden characters) marks each special character, in the open
 * editor (`tiptap-whitespace.ts`) and in a closed row (`WhitespaceText`).
 * The classes are in index.css:
 *   ws-dot  a space (·); ws-tab a tab (→); ws-nbsp a non-breaking space (°);
 *   ws-zw   a zero-width character (a thin grey bar); ws-shy a soft hyphen (¬);
 *   ws-tint a light tint behind a character that looks like a common one
 *           (a thin space beside a space, a non-breaking hyphen beside "-").
 * `keep` is the character a closed row keeps on screen under its marker, so
 * spaces still wrap; without it the marker stands alone. `name` is the
 * marker's tooltip.
 */
export interface WhitespaceMarker {
  cls: string
  name: string
  keep?: string
}

const space = (name: string, ch: string): WhitespaceMarker => ({ cls: 'ws-dot ws-tint', name, keep: ch })
// A zero-width character stays in the text under its mark: direction marks
// order right-to-left text and joiners shape letters, even with ¶ on.
const zeroWidth = (name: string, ch: string): WhitespaceMarker => ({ cls: 'ws-zw', name, keep: ch })
// A line or page separator would break the line in a closed row, so its mark
// stands alone there.
const separator = (name: string): WhitespaceMarker => ({ cls: 'ws-zw', name })

export const WS_MARKERS: Record<string, WhitespaceMarker> = {
  ' ': { cls: 'ws-dot', name: 'Space', keep: ' ' },
  '\t': { cls: 'ws-tab', name: 'Tab', keep: '\t' },
  '\u00A0': { cls: 'ws-nbsp', name: 'Non-breaking space', keep: '\u00A0' },
  '\u202F': { cls: 'ws-nbsp', name: 'Narrow non-breaking space', keep: '\u202F' },
  '\u2002': space('En space', '\u2002'),
  '\u2003': space('Em space', '\u2003'),
  '\u2004': space('Three-per-em space', '\u2004'),
  '\u2005': space('Four-per-em space', '\u2005'),
  '\u2006': space('Six-per-em space', '\u2006'),
  '\u2007': space('Figure space', '\u2007'),
  '\u2008': space('Punctuation space', '\u2008'),
  '\u2009': space('Thin space', '\u2009'),
  '\u200A': space('Hair space', '\u200A'),
  '\u205F': space('Medium mathematical space', '\u205F'),
  '\u3000': space('Ideographic space', '\u3000'),
  '\u2011': { cls: 'ws-tint', name: 'Non-breaking hyphen', keep: '\u2011' },
  '\u00AD': { cls: 'ws-shy', name: 'Soft hyphen' },
  '\u200B': zeroWidth('Zero-width space', '\u200B'),
  '\u200C': zeroWidth('Zero-width non-joiner', '\u200C'),
  '\u200D': zeroWidth('Zero-width joiner', '\u200D'),
  '\u2060': zeroWidth('Word joiner', '\u2060'),
  '\uFEFF': zeroWidth('Zero-width no-break space', '\uFEFF'),
  '\u200E': zeroWidth('Left-to-right mark', '\u200E'),
  '\u200F': zeroWidth('Right-to-left mark', '\u200F'),
  '\u061C': zeroWidth('Arabic letter mark', '\u061C'),
  '\u2066': zeroWidth('Left-to-right isolate', '\u2066'),
  '\u2067': zeroWidth('Right-to-left isolate', '\u2067'),
  '\u2068': zeroWidth('First strong isolate', '\u2068'),
  '\u2069': zeroWidth('Pop directional isolate', '\u2069'),
  '\u2028': separator('Line separator'),
  '\u2029': separator('Paragraph separator'),
  '\u180E': zeroWidth('Mongolian vowel separator', '\u180E'),
  '\u000C': separator('Form feed'),
}
