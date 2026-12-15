import { describe, it, expect } from 'vitest'
import { formatShortcut } from './platform'

describe('formatShortcut', () => {
  it('writes Windows and Linux keys as words joined by +', () => {
    expect(formatShortcut(['mod', 'alt', 'Enter'], false)).toBe('Ctrl+Alt+Enter')
    expect(formatShortcut(['alt', 'shift', 'T'], false)).toBe('Alt+Shift+T')
    expect(formatShortcut(['shift', 'Click #'], false)).toBe('Shift+Click #')
  })

  it('writes Mac modifiers as glyphs written together', () => {
    expect(formatShortcut(['mod', 'alt', 'Enter'], true)).toBe('⌘⌥Enter')
    expect(formatShortcut(['alt', 'shift', 'T'], true)).toBe('⌥⇧T')
    expect(formatShortcut(['shift', 'Click #'], true)).toBe('⇧Click #')
  })

  it('leaves a key with no modifier as it is', () => {
    expect(formatShortcut(['F8'], true)).toBe('F8')
    expect(formatShortcut(['F8'], false)).toBe('F8')
  })
})
