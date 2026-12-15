import { describe, it, expect, afterEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { Wordmark } from './Wordmark'
import { THEMED_WORDMARKS } from './wordmark-themes'
import { BUILTIN_PALETTES } from '@/lib/palettes'
import { getApricotO, toggleApricotO } from '@/lib/apricot-o'
import { queryKeys } from '@/lib/query-keys'
import { withQueryClient } from '@/test/query-client'

// The appearance in the query cache, with an event theme picked by hand (or
// none) and automatic event themes off, so the result does not depend on the date.
const appearance = (eventPalette: string) => ({
  light_palette: 'paper', dark_palette: 'dim', event_palette: eventPalette, event_auto: false, event_auto_off: '', custom_palettes: [],
})

function renderWithEvent(eventPalette: string) {
  const { qc, wrapper } = withQueryClient()
  qc.setQueryData(queryKeys.appearance.current, appearance(eventPalette))
  return { qc, ...render(<Wordmark />, { wrapper }) }
}

describe('Wordmark', () => {
  it('reads OpenLoc without an event theme', () => {
    const { container } = renderWithEvent('')
    expect(container).toHaveTextContent(/^OpenLoc$/)
  })

  it('switches to the themed version when its event theme is picked, and back', async () => {
    const { qc } = renderWithEvent('')
    expect(screen.queryByText('eltiemeso')).toBeNull()

    act(() => { qc.setQueryData(queryKeys.appearance.current, appearance('eltiemeso')) })
    await waitFor(() => expect(screen.getByText('eltiemeso', { selector: '.sr-only' })).toBeInTheDocument())

    act(() => { qc.setQueryData(queryKeys.appearance.current, appearance('')) })
    await waitFor(() => expect(screen.queryByText('eltiemeso')).toBeNull())
  })

  // The drawn letters (a snowman or a pumpkin for the O) must not reach
  // a screen reader: it reads the hidden plain name instead.
  it.each(['new-year', 'halloween'])('%s still reads OpenLoc to a screen reader', id => {
    const { container } = renderWithEvent(id)
    expect(container.querySelector('.sr-only')).toHaveTextContent(/^OpenLoc$/)
    const drawn = container.querySelector('[aria-hidden="true"]')!
    expect(drawn.textContent).not.toBe('OpenLoc')
  })

  describe('apricot O', () => {
    afterEach(() => { if (getApricotO()) act(() => toggleApricotO()) })

    it('swaps the O for an apricot on a plain palette, keeping the palette colors, and back', () => {
      const { container } = renderWithEvent('')
      act(() => toggleApricotO())
      const drawn = container.querySelector('[aria-hidden="true"]')!
      expect(drawn.textContent).toBe('penLoc')
      expect(drawn.querySelector('svg')).not.toBeNull()
      expect(container.querySelector('.sr-only')).toHaveTextContent(/^OpenLoc$/)
      // No color of its own: the letters take the wordmark's palette text color.
      expect(drawn.className).not.toMatch(/text-\[#/)
      act(() => toggleApricotO())
      expect(container).toHaveTextContent(/^OpenLoc$/)
    })

    it('gives way to an event theme', () => {
      act(() => toggleApricotO())
      renderWithEvent('halloween')
      expect(screen.getByText('penLoc').className).toContain('text-[#fb923c]')
    })
  })

  it('every themed wordmark belongs to a built-in palette', () => {
    const ids = new Set(BUILTIN_PALETTES.map(p => p.id))
    for (const id of Object.keys(THEMED_WORDMARKS)) expect(ids).toContain(id)
  })
})
