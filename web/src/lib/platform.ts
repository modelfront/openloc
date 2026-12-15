// Platform detection for keyboard-shortcut hints. `navigator.platform` is
// deprecated but is the only synchronous signal available at module scope;
// userAgentData is async and unavailable on Safari and Firefox.
export const isMac =
  typeof navigator !== 'undefined' && navigator.platform.toUpperCase().indexOf('MAC') >= 0

// Modifier glyph for a shortcut label. Mac glyphs concatenate (`⌘Enter`);
// word forms need a separator (`Ctrl+Enter`), so callers rendering a word
// form must add the `+` themselves.
export const modKey = isMac ? '⌘' : 'Ctrl'
export const altKey = isMac ? '⌥' : 'Alt'

const MAC_MODIFIERS: Record<string, string> = { mod: '⌘', alt: '⌥', shift: '⇧' }
const WORD_MODIFIERS: Record<string, string> = { mod: 'Ctrl', alt: 'Alt', shift: 'Shift' }

/**
 * A shortcut label from its keys, modifiers first ('mod', 'alt', 'shift'):
 * Mac glyphs written together (`⌘⌥Enter`), elsewhere words joined by `+`
 * (`Ctrl+Alt+Enter`).
 */
export function formatShortcut(keys: string[], mac = isMac): string {
  return mac
    ? keys.map(k => MAC_MODIFIERS[k] ?? k).join('')
    : keys.map(k => WORD_MODIFIERS[k] ?? k).join('+')
}
