import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { HeaderDecorations, HeaderIcons, EVENT_HEADER_DECORATIONS } from './HeaderDecorations'
import { EVENT_PALETTES } from '@/lib/palettes'
import { queryKeys } from '@/lib/query-keys'
import { withQueryClient } from '@/test/query-client'

// The appearance in the query cache, with an event theme picked by hand (or
// none) and automatic event themes off, so the result does not depend on the date.
function renderWithEvent(eventPalette: string) {
  const { qc, wrapper } = withQueryClient()
  qc.setQueryData(queryKeys.appearance.current, {
    light_palette: 'paper', dark_palette: 'dim', event_palette: eventPalette, event_auto: false, event_auto_off: '', custom_palettes: [],
  })
  return render(<><HeaderDecorations /><HeaderIcons /></>, { wrapper })
}

describe('HeaderDecorations', () => {
  it('draws nothing without an event theme, and the icon zone stays as an empty spacer', () => {
    renderWithEvent('')
    expect(screen.queryByTestId('header-decorations')).toBeNull()
    expect(screen.getByTestId('header-icon-zone')).toBeEmptyDOMElement()
  })

  // Decorations sit behind the header's controls: a layer that took clicks
  // or reached a screen reader would get in the way of the org switcher.
  // The snow drift and the cobwebs are edge pieces; eltiemeso has none.
  it.each([
    ['eltiemeso', false],
    ['new-year', true],
    ['halloween', true],
  ])('%s draws only what takes no clicks and is hidden from screen readers', (id, hasEdges) => {
    renderWithEvent(id)
    const zone = screen.getByTestId('header-icon-zone')
    expect(zone).toHaveAttribute('aria-hidden', 'true')
    expect(zone).toHaveClass('pointer-events-none')
    expect(zone.firstElementChild).not.toBeNull()
    const edges = screen.queryByTestId('header-decorations')
    expect(edges !== null).toBe(hasEdges)
    if (edges) {
      expect(edges).toHaveAttribute('aria-hidden', 'true')
      expect(edges).toHaveClass('pointer-events-none')
    }
  })

  // The zone is a flex item between the org switcher and the controls: it
  // takes only the free space, so a long org or user name never runs into an
  // icon. Only the marked edge pieces (cobwebs, the snow drift) span the header.
  it.each(EVENT_PALETTES.map(p => p.id))('%s keeps its icons in the zone that takes only the free space', id => {
    renderWithEvent(id)
    const zone = screen.getByTestId('header-icon-zone')
    expect(zone).toHaveClass('flex-1', 'min-w-0', 'overflow-hidden')
    expect(zone.querySelectorAll('svg, span').length).toBeGreaterThan(0)
    const edges = screen.queryByTestId('header-decorations')
    const stray = [...(edges?.querySelectorAll('svg, span') ?? [])].filter(el => !el.closest('[data-decor-edge]'))
    expect(stray).toEqual([])
  })

  it('every event theme has decorations, and nothing else does', () => {
    expect(Object.keys(EVENT_HEADER_DECORATIONS).sort()).toEqual(EVENT_PALETTES.map(p => p.id).sort())
  })
})
