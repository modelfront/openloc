/** One character the editor's symbols menu inserts. */
export interface SpecialCharacter {
  char: string
  name: string
  /** What the menu shows for a character that has no visible shape. */
  label?: string
  /** The shortcut that inserts it, in `formatShortcut` keys. */
  keys?: string[]
}

export interface SpecialCharacterGroup {
  title: string
  chars: SpecialCharacter[]
}

/** The non-breaking space, which Mod+Shift+Space inserts. */
export const NBSP = '\u00A0'

/**
 * The symbols menu, in the groups translators reach for: the spaces, joiners
 * and hyphens a keyboard cannot type, typographic dashes, quotes and brackets,
 * punctuation and signs, numbers and units, currencies, and the direction
 * marks for right-to-left text.
 */
export const SPECIAL_CHARACTER_GROUPS: SpecialCharacterGroup[] = [
  {
    title: 'Spaces and hyphens',
    chars: [
      { char: NBSP, name: 'Non-breaking space', label: 'NBSP', keys: ['mod', 'shift', 'Space'] },
      { char: '\u202F', name: 'Narrow non-breaking space', label: 'NNBSP' },
      { char: '\u2009', name: 'Thin space', label: 'THSP' },
      { char: '\u2007', name: 'Figure space', label: 'FIGSP' },
      { char: '\u200B', name: 'Zero-width space', label: 'ZWSP' },
      { char: '\u200C', name: 'Zero-width non-joiner', label: 'ZWNJ' },
      { char: '\u200D', name: 'Zero-width joiner', label: 'ZWJ' },
      { char: '\u2060', name: 'Word joiner', label: 'WJ' },
      { char: '\u2011', name: 'Non-breaking hyphen', label: 'NBHY' },
      { char: '\u00AD', name: 'Soft hyphen', label: 'SHY' },
    ],
  },
  {
    title: 'Dashes',
    chars: [
      { char: '\u2013', name: 'En dash' },
      { char: '\u2014', name: 'Em dash' },
      { char: '\u2212', name: 'Minus sign' },
    ],
  },
  {
    title: 'Quotation marks and brackets',
    chars: [
      { char: '\u201C', name: 'Left double quote' },
      { char: '\u201D', name: 'Right double quote' },
      { char: '\u201E', name: 'Low double quote' },
      { char: '\u2018', name: 'Left single quote' },
      { char: '\u2019', name: 'Right single quote, apostrophe' },
      { char: '\u201A', name: 'Low single quote' },
      { char: '\u00AB', name: 'Left guillemet' },
      { char: '\u00BB', name: 'Right guillemet' },
      { char: '\u2039', name: 'Left single guillemet' },
      { char: '\u203A', name: 'Right single guillemet' },
      { char: '\u300C', name: 'Left corner bracket' },
      { char: '\u300D', name: 'Right corner bracket' },
      { char: '\u300E', name: 'Left white corner bracket' },
      { char: '\u300F', name: 'Right white corner bracket' },
    ],
  },
  {
    title: 'Punctuation and signs',
    chars: [
      { char: '\u00A1', name: 'Inverted exclamation mark' },
      { char: '\u00BF', name: 'Inverted question mark' },
      { char: '\u2026', name: 'Ellipsis' },
      { char: '\u2022', name: 'Bullet' },
      { char: '\u00B7', name: 'Middle dot' },
      { char: '\u00A7', name: 'Section sign' },
      { char: '\u00B6', name: 'Pilcrow' },
      { char: '\u2020', name: 'Dagger' },
      { char: '\u2021', name: 'Double dagger' },
      { char: '\u00A9', name: 'Copyright' },
      { char: '\u00AE', name: 'Registered' },
      { char: '\u2122', name: 'Trademark' },
      { char: '\u2192', name: 'Right arrow' },
      { char: '\u2190', name: 'Left arrow' },
      { char: '\u2713', name: 'Check mark' },
    ],
  },
  {
    title: 'Numbers and units',
    chars: [
      { char: '\u00B0', name: 'Degree' },
      { char: '\u2032', name: 'Prime (feet, minutes)' },
      { char: '\u2033', name: 'Double prime (inches, seconds)' },
      { char: '\u00BD', name: 'One half' },
      { char: '\u00BC', name: 'One quarter' },
      { char: '\u00BE', name: 'Three quarters' },
      { char: '\u00B2', name: 'Superscript two' },
      { char: '\u00B3', name: 'Superscript three' },
      { char: '\u00B5', name: 'Micro sign' },
      { char: '\u2030', name: 'Per mille' },
      { char: '\u00D7', name: 'Multiplication sign' },
      { char: '\u00F7', name: 'Division sign' },
      { char: '\u00B1', name: 'Plus-minus sign' },
      { char: '\u2264', name: 'Less than or equal to' },
      { char: '\u2265', name: 'Greater than or equal to' },
      { char: '\u2248', name: 'Almost equal to' },
      { char: '\u2260', name: 'Not equal to' },
    ],
  },
  {
    title: 'Currency',
    chars: [
      { char: '\u20AC', name: 'Euro' },
      { char: '\u00A3', name: 'Pound' },
      { char: '\u00A5', name: 'Yen' },
      { char: '\u00A2', name: 'Cent' },
      { char: '\u20B9', name: 'Indian rupee' },
      { char: '\u20BD', name: 'Ruble' },
      { char: '\u20A9', name: 'Won' },
      { char: '\u20BA', name: 'Turkish lira' },
    ],
  },
  {
    title: 'Direction marks',
    chars: [
      { char: '\u200E', name: 'Left-to-right mark', label: 'LRM' },
      { char: '\u200F', name: 'Right-to-left mark', label: 'RLM' },
      { char: '\u061C', name: 'Arabic letter mark', label: 'ALM' },
      { char: '\u2066', name: 'Left-to-right isolate', label: 'LRI' },
      { char: '\u2067', name: 'Right-to-left isolate', label: 'RLI' },
      { char: '\u2069', name: 'Pop directional isolate', label: 'PDI' },
    ],
  },
]
