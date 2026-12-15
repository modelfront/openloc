import { describe, it, expect } from 'vitest'
import { render } from '@testing-library/react'
import { WhitespaceText } from '../components/SegmentRow.shared'
import { SPECIAL_CHARACTER_GROUPS } from './special-characters'
import { WS_MARKERS } from './whitespace-markers'
import { expectTooltip } from '@/test/tooltip'
// The markers carry data-tooltip; the app's one layer shows it, as in main.tsx.
import { DataTooltipLayer } from '@/components/ui/data-tooltip-layer'

describe('WS_MARKERS', () => {
  // Every invisible character the symbols menu inserts must show with ¶ on.
  it('marks every character the symbols menu shows by a short name', () => {
    const invisible = SPECIAL_CHARACTER_GROUPS.flatMap(g => g.chars).filter(c => c.label)
    expect(invisible.length).toBeGreaterThan(0)
    for (const c of invisible) expect(WS_MARKERS[c.char], c.name).toBeDefined()
  })
})

describe('WhitespaceText markers in a closed row', () => {
  const marker = (text: string) => {
    const { container } = render(<><WhitespaceText text={`a${text}b`} /><DataTooltipLayer /></>)
    return container.querySelector('[class^="ws-"]') as HTMLElement
  }

  it('tints a thin space and a non-breaking hyphen, keeping the character', async () => {
    const thin = marker(' ')
    expect(thin).toHaveClass('ws-dot', 'ws-tint')
    await expectTooltip(thin, 'Thin space')
    expect(thin.textContent).toBe(' ')

    const nbhy = marker('‑')
    expect(nbhy).toHaveClass('ws-tint')
    await expectTooltip(nbhy, 'Non-breaking hyphen')
    expect(nbhy.textContent).toBe('‑')
  })

  it('draws a soft hyphen and the zero-width characters as named markers', async () => {
    const shy = marker('­')
    expect(shy).toHaveClass('ws-shy')
    await expectTooltip(shy, 'Soft hyphen')
    expect(shy).toHaveAttribute('data-plain', '­')

    for (const [ch, name] of [['​', 'Zero-width space'], ['⁠', 'Word joiner'], ['‎', 'Left-to-right mark'], ['‏', 'Right-to-left mark']]) {
      const zw = marker(ch)
      expect(zw).toHaveClass('ws-zw')
      await expectTooltip(zw, name)
    }
  })

  // Direction marks order right-to-left text and joiners shape Persian and
  // Indic letters: with ¶ on they stay in the text, under their mark.
  it('keeps direction marks and joiners in the text', () => {
    for (const ch of ['\u200E', '\u200F', '\u061C', '\u2066', '\u2067', '\u2068', '\u2069', '\u200C', '\u200D', '\u2060', '\u200B']) {
      const { container } = render(<WhitespaceText text={`a${ch}b`} />)
      expect(container.textContent, WS_MARKERS[ch].name).toBe(`a${ch}b`)
    }
  })

  it('a plain space keeps its dot without a tint', async () => {
    const { container } = render(<><WhitespaceText text="a b" /><DataTooltipLayer /></>)
    const dot = container.querySelector('.ws-dot')!
    expect(dot).not.toHaveClass('ws-tint')
    await expectTooltip(dot, 'Space')
  })
})
