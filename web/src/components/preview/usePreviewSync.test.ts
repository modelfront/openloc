import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { resolvePreviewMarks } from '@/lib/preview-marks'
import { ACTIVE_CLASS, usePreviewSync, type PreviewSyncOptions } from './usePreviewSync'

/** A frame document with a window, as the pane has. */
function frameDoc(body: string): Document {
  const frame = document.createElement('iframe')
  document.body.appendChild(frame)
  const doc = frame.contentDocument!
  doc.body.innerHTML = body
  return doc
}

afterEach(() => { document.body.innerHTML = '' })

function setup(body: string, opts: Partial<PreviewSyncOptions> = {}) {
  const doc = frameDoc(body)
  const segments = resolvePreviewMarks(doc)
  const onSelect = vi.fn()
  const initial: PreviewSyncOptions = { doc, segments, activeSegmentId: null, draft: null, saved: null, onSelect, ...opts }
  const hook = renderHook((p: PreviewSyncOptions) => usePreviewSync(p), { initialProps: initial })
  return { doc, segments, onSelect, rerender: (p: Partial<PreviewSyncOptions>) => hook.rerender({ ...initial, ...p }), hook }
}

const cell = (doc: Document, id: number) => doc.querySelector(`[data-seg="${id}"]`) as HTMLElement

describe('usePreviewSync', () => {
  it('highlights the active segment and moves the highlight with it', () => {
    const { doc, rerender } = setup('<p data-seg="1">One</p><p data-seg="2">Two</p>', { activeSegmentId: 1 })
    expect(cell(doc, 1).classList.contains(ACTIVE_CLASS)).toBe(true)
    rerender({ activeSegmentId: 2 })
    expect(cell(doc, 1).classList.contains(ACTIVE_CLASS)).toBe(false)
    expect(cell(doc, 2).classList.contains(ACTIVE_CLASS)).toBe(true)
  })

  it('scrolls the active segment into view only when it is out of view', () => {
    const { doc, rerender } = setup('<p data-seg="1">One</p><p data-seg="2">Two</p>')
    const scroll = vi.fn()
    for (const id of [1, 2]) cell(doc, id).scrollIntoView = scroll
    const view = doc.defaultView!
    cell(doc, 1).getBoundingClientRect = () => ({ top: 10, bottom: 30, left: 0, right: 50 }) as DOMRect
    cell(doc, 2).getBoundingClientRect = () => ({ top: view.innerHeight + 100, bottom: view.innerHeight + 120, left: 0, right: 50 }) as DOMRect
    rerender({ activeSegmentId: 1 })
    expect(scroll).not.toHaveBeenCalled()
    rerender({ activeSegmentId: 2 })
    expect(scroll).toHaveBeenCalledTimes(1)
  })

  it('opens the clicked segment and never follows a link', () => {
    const { doc, onSelect } = setup('<a href="https://example.com"><span data-seg="7">Link</span></a><p>plain</p>')
    const click = new MouseEvent('click', { bubbles: true, cancelable: true })
    cell(doc, 7).dispatchEvent(click)
    expect(onSelect).toHaveBeenCalledWith(7)
    expect(click.defaultPrevented).toBe(true)
    doc.querySelector('p')!.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    expect(onSelect).toHaveBeenCalledTimes(1)
  })

  it('shows the draft live, and the source when the draft is emptied', () => {
    const { doc, rerender } = setup('<p data-seg="3">Hello</p>', { activeSegmentId: 3, draft: { text: 'Hello', source: 'Hello' } })
    rerender({ activeSegmentId: 3, draft: { text: 'Bonjour', source: 'Hello' } })
    expect(cell(doc, 3).textContent).toBe('Bonjour')
    rerender({ activeSegmentId: 3, draft: { text: '', source: 'Hello' } })
    expect(cell(doc, 3).textContent).toBe('Hello')
  })

  it('keeps the formatting of a segment that is opened but not edited', () => {
    const { doc } = setup('<p><span data-seg="4">Read </span><b><span data-seg="4">the</span></b><span data-seg="4"> guide</span></p>', {
      activeSegmentId: 4,
      draft: { text: 'Read <g id="1">the</g> guide', source: 'Read the guide' },
    })
    expect(doc.querySelector('b')!.textContent).toBe('the')
  })

  it('reads a line-break tag as the plain text its stored form has', () => {
    const { doc, rerender } = setup('<p><span data-seg="9">Hello</span></p>', { activeSegmentId: 9, draft: { text: '', source: 'Hello' } })
    rerender({ activeSegmentId: 9, draft: { text: 'Eins<x id="1" ctype="lb"/>Zwei', source: 'Hello' } })
    expect(cell(doc, 9).textContent).toBe('Eins\nZwei')
    rerender({ activeSegmentId: 9, draft: { text: 'Eins<x id="1" ctype="lb"></x>Zwei', source: 'Hello' } })
    expect(cell(doc, 9).textContent).toBe('EinsZwei')
  })

  it('reads an entity tag as its character: an opened segment keeps its link, a draft its no-break space', () => {
    const tag = (id: number, markup: string) => `<x id="${id}" ctype="x-pattern" original_markup="${markup}"/>`
    const source = `Machine ${tag(1, '&lt;a href=&quot;/x&quot;&gt;')}quality${tag(2, '&amp;nbsp;')}prediction${tag(3, '&lt;/a&gt;')}`
    const { doc, rerender } = setup('<p><span data-seg="9">Machine </span><a href="/x"><span data-seg="9">quality prediction</span></a></p>', {
      activeSegmentId: 9,
      draft: { text: '', source },
    })
    expect(doc.querySelector('a')?.textContent).toBe('quality prediction')
    rerender({ activeSegmentId: 9, draft: { text: `Maschinen${tag(2, '&amp;nbsp;')}qualität`, source } })
    expect(cell(doc, 9).textContent).toBe('Maschinen qualität')
  })

  it('shows the code a tag pattern protects, and still hides a protected markup tag', () => {
    const tag = (id: number, markup: string) => `<x id="${id}" ctype="x-pattern" original_markup="${markup}"/>`
    const { doc, rerender } = setup('<p><span data-seg="9">Energy saving window</span></p>', {
      activeSegmentId: 9,
      draft: { text: '', source: `Energy saving ${tag(1, 'window')}` },
    })
    rerender({ activeSegmentId: 9, draft: { text: `Energiesparendes ${tag(1, 'window')}${tag(2, '&lt;br/&gt;')}`, source: `Energy saving ${tag(1, 'window')}` } })
    expect(cell(doc, 9).textContent).toBe('Energiesparendes window')
  })

  it('keeps an MDX expression hidden, as the MDX preview draws none', () => {
    const tag = `<x id="1" ctype="x-pattern" original_markup="{props.name}"/>`
    const { doc, rerender } = setup('<p><span data-seg="9">Hello <b>there</b></span></p>', { format: 'mdx' })
    rerender({ format: 'mdx', activeSegmentId: 9, draft: { text: '', source: `Hello ${tag}there` } })
    expect(doc.querySelector('b')?.textContent).toBe('there')
    // Other code an MDX pattern protects is drawn, so it shows live too.
    const code = `<x id="2" ctype="x-pattern" original_markup="%s"/>`
    const other = setup('<p><span data-seg="9">Hello %s <b>there</b></span></p>', { format: 'mdx' })
    other.rerender({ format: 'mdx', activeSegmentId: 9, draft: { text: '', source: `Hello ${code} there` } })
    expect(other.doc.querySelector('b')?.textContent).toBe('there')
  })

  it("keeps an opened segment's link when the editor's draft drops its no-break space tag", () => {
    // The editor reports its text without tag chips: "quality&nbsp;prediction" reads "qualityprediction".
    const { doc } = setup('<p><span data-seg="10">Machine </span><a href="/x"><span data-seg="10">quality prediction</span></a></p>', {
      activeSegmentId: 10,
      draft: { text: 'Machine qualityprediction', source: 'Machine qualityprediction' },
    })
    expect(doc.querySelector('a')?.textContent).toBe('quality prediction')
  })

  it('gives a segment its formatting back when the draft returns to the text it was rendered with', () => {
    const body = '<p><span data-seg="11">Read </span><a href="/x"><span data-seg="11">the guide</span></a></p>'
    // The editor reports an empty draft for a moment while it loads, so the source shows.
    const { doc, rerender } = setup(body, { activeSegmentId: 11, draft: { text: '', source: 'Read the manual' } })
    expect(doc.querySelector('a')?.textContent).toBe('')
    rerender({ activeSegmentId: 11, draft: { text: 'Read the guide', source: 'Read the manual' } })
    expect(doc.querySelector('a')?.textContent).toBe('the guide')
  })

  it('shows an edit that only adds a space', () => {
    const { doc, rerender } = setup('<p><span data-seg="12">Read theguide</span></p>', { activeSegmentId: 12, draft: { text: 'Read theguide', source: 'x' } })
    rerender({ activeSegmentId: 12, draft: { text: 'Read the guide', source: 'x' } })
    expect(cell(doc, 12).textContent).toBe('Read the guide')
  })

  it('writes in a translation saved after the render, not the text it was rendered with', () => {
    const saved1 = new Map([[5, 'Old'], [6, 'Same']])
    const { doc, rerender } = setup('<p data-seg="5">Old</p><p data-seg="6"><b>Same</b></p>', { saved: saved1 })
    expect(doc.querySelector('b')).not.toBeNull()
    rerender({ saved: new Map([[5, 'New'], [6, 'Same']]) })
    expect(cell(doc, 5).textContent).toBe('New')
    expect(doc.querySelector('b')?.textContent).toBe('Same')
  })

  it('shows nothing live on the source side', () => {
    const { doc, rerender } = setup('<p data-seg="8">Source</p>', { activeSegmentId: 8, draft: null, saved: null })
    rerender({ activeSegmentId: 8, draft: null, saved: null })
    expect(cell(doc, 8).textContent).toBe('Source')
  })
})
