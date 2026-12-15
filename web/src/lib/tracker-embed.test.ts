import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { appPathOf, framePathOf, issueIdOf, trackerLook, withPaletteAnchors } from './tracker-embed'
import { BUILTIN_PALETTES, DEFAULT_DARK_ID } from './palettes'

describe('trackerLook', () => {
  // A day with no event theme: a missing appearance takes automatic themes as on.
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 5, 15, 12))
  })
  afterEach(() => { vi.useRealTimers() })

  it('sends a built-in palette by its id', () => {
    expect(trackerLook('dark', null)).toEqual({ theme: 'dark', palette: DEFAULT_DARK_ID })
  })

  it('sends a custom palette as its anchors', () => {
    const anchors = { bg: '#000000', surface: '#111111', elevated: '#222222', border: '#333333', text: '#ffffff', muted: '#999999', accent: '#ff0000' }
    const look = trackerLook('light', { light_palette: 'mine', event_auto: false, custom_palettes: [{ id: 'mine', name: 'Mine', mode: 'light', anchors }] })
    expect(look).toEqual({ theme: 'light', anchors })
  })

  // The tracker knows the light and dark built-ins by id, not the event
  // themes: it gets the event theme's own mode and its colors.
  it('sends an event theme as its mode and anchors, whatever the shown mode', () => {
    const halloween = BUILTIN_PALETTES.find(p => p.id === 'halloween')!
    expect(trackerLook('light', { light_palette: 'paper', event_palette: 'halloween', event_auto: false, custom_palettes: [] }))
      .toEqual({ theme: 'dark', anchors: halloween.anchors })
  })

  it('sends the event theme of the day when nothing is picked', () => {
    vi.setSystemTime(new Date(2026, 9, 30, 12))
    const halloween = BUILTIN_PALETTES.find(p => p.id === 'halloween')!
    expect(trackerLook('light', null)).toEqual({ theme: 'dark', anchors: halloween.anchors })
  })
})

describe('withPaletteAnchors', () => {
  it('adds the anchors to the query and keeps the pass in the fragment', () => {
    const url = withPaletteAnchors('https://t.example.com/embed/?i=x&theme=light#/issues?pass=abc', { bg: '#000000' } as never)
    const u = new URL(url)
    expect(u.hash).toBe('#/issues?pass=abc')
    const raw = u.searchParams.get('palette_anchors')!
    expect(JSON.parse(atob(raw.replace(/-/g, '+').replace(/_/g, '/')))).toEqual({ bg: '#000000' })
  })

  it('leaves the address alone without anchors', () => {
    expect(withPaletteAnchors('https://t.example.com/embed/#/issues', undefined)).toBe('https://t.example.com/embed/#/issues')
  })
})

describe('issueIdOf', () => {
  it('reads the issue of an issue page and nothing else', () => {
    expect(issueIdOf('/issues/12')).toBe(12)
    expect(issueIdOf('/issues')).toBeUndefined()
    expect(issueIdOf('/issues/12/x')).toBeUndefined()
  })
})

// The tracker's page uses /issues in both views; the app keeps the team's view under /platform.
describe('the app path of each view', () => {
  it('maps the frame path to the app path and back', () => {
    expect(appPathOf('member', '/issues/7')).toBe('/issues/7')
    expect(appPathOf('team', '/issues/7')).toBe('/platform/issues/7')
    expect(appPathOf('team', '/issues')).toBe('/platform/issues')
    expect(framePathOf('member', '/issues/7')).toBe('/issues/7')
    expect(framePathOf('team', '/platform/issues/7')).toBe('/issues/7')
    expect(framePathOf('team', '/platform/issues')).toBe('/issues')
  })

  it('opens the list for a path that is not one of the view’s', () => {
    expect(framePathOf('team', '/issues/7')).toBe('/issues')
    expect(framePathOf('team', '/platform/orgs')).toBe('/issues')
    expect(framePathOf('member', '/projects/7')).toBe('/issues')
  })
})
