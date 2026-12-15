import { describe, it, expect } from 'vitest'
import { collectSegments, resolvePreviewMarks, segmentAt, setSegmentText, stripMarks } from './preview-marks'

/** The server's marks around text (internal/preview/marks.go). */
function mark(id: number, text: string): string {
  const digits = [...String(id)].map(d => String.fromCharCode(0xe010 + Number(d))).join('')
  return `\uE000${digits}\uE001${text}\uE002${digits}\uE003`
}
const open = (id: number) => mark(id, '').split('\uE002')[0]
const close = (id: number) => '\uE002' + mark(id, '').split('\uE002')[1]

function docOf(body: string, head = ''): Document {
  return new DOMParser().parseFromString(`<html><head>${head}</head><body>${body}</body></html>`, 'text/html')
}

const texts = (els: HTMLElement[] | undefined) => (els ?? []).map(e => e.textContent).join('|')

describe('resolvePreviewMarks', () => {
  it('marks SVG text with a <tspan>, which a drawing shows, and leaves <desc> unmarked', () => {
    const doc = docOf(`<svg viewBox="0 0 10 10"><desc>${mark(4, 'About')}</desc><text x="1" y="2">${open(3)}Save <tspan x="1" y="4">the</tspan> date${close(3)}</text></svg>`)
    const segs = resolvePreviewMarks(doc)
    const els = segs.get(3) ?? []
    expect(texts(els)).toBe('Save |the| date')
    for (const el of els) {
      expect(el.namespaceURI).toBe('http://www.w3.org/2000/svg')
      expect(el.localName).toBe('tspan')
      expect(el.getAttribute('class')).toBe('ol-seg')
    }
    expect(segs.has(4)).toBe(false)
    expect(doc.querySelector('desc')!.textContent).toBe('About')
  })

  it('wraps each marked range in a span carrying its segment id', () => {
    const doc = docOf(`<h1>${mark(12, 'Title')}</h1><p>${mark(13, 'One.')} ${mark(14, 'Two.')}</p>`)
    const segs = resolvePreviewMarks(doc)
    expect(texts(segs.get(12))).toBe('Title')
    expect(texts(segs.get(13))).toBe('One.')
    expect(texts(segs.get(14))).toBe('Two.')
    expect(doc.querySelector('p')!.textContent).toBe('One. Two.')
    expect(doc.body.textContent).not.toMatch(/[\uE000-\uE01F]/)
  })

  it('splits a range that crosses formatting into one span per text slice', () => {
    const doc = docOf(`<p>${open(7)}Read <b>the</b> guide${close(7)}.</p>`)
    const segs = resolvePreviewMarks(doc)
    expect(texts(segs.get(7))).toBe('Read |the| guide')
    expect(doc.querySelector('b span[data-seg="7"]')?.textContent).toBe('the')
    expect(doc.querySelector('p')!.textContent).toBe('Read the guide.')
  })

  it('gives an empty range a span, so live text has somewhere to go', () => {
    const segs = resolvePreviewMarks(docOf(`<p>${mark(5, '')}</p>`))
    expect(segs.get(5)).toHaveLength(1)
    expect(texts(segs.get(5))).toBe('')
  })

  it('drops unpaired and malformed marks without wrapping anything', () => {
    const doc = docOf(`<p>${open(1)}dangling</p><p>${close(2)}stray</p><p>\uE000\uE001broken${mark(3, 'ok')}</p>`)
    const segs = resolvePreviewMarks(doc)
    expect([...segs.keys()]).toEqual([3])
    expect(doc.body.textContent).toBe('danglingstraybrokenok')
  })

  it('strips marks where no span can go: attributes, the title, style', () => {
    const doc = docOf(`<img alt="${mark(9, 'Logo')}"><p>${mark(10, 'Hi')}</p>`, `<title>${mark(8, 'Page')}</title>`)
    const segs = resolvePreviewMarks(doc)
    expect(doc.querySelector('img')!.getAttribute('alt')).toBe('Logo')
    expect(doc.title).toBe('Page')
    expect([...segs.keys()]).toEqual([10])
  })

  it('collects cells the server already marked, one cell for several segments too', () => {
    const doc = docOf('<table><tr><td data-seg="21">A</td><td data-seg="22 23">B</td><td>C</td></tr></table>')
    const segs = resolvePreviewMarks(doc)
    expect(texts(segs.get(21))).toBe('A')
    expect(segs.get(22)).toEqual(segs.get(23))
  })
})

describe('segmentAt', () => {
  it('names the segment of the clicked element or its ancestor', () => {
    const doc = docOf('<div data-seg="4 5"><b id="x">B</b></div><p id="y">none</p>')
    expect(segmentAt(doc.getElementById('x'))).toBe(4)
    expect(segmentAt(doc.getElementById('y'))).toBeNull()
    expect(segmentAt(null)).toBeNull()
  })
})

describe('setSegmentText', () => {
  it('writes the text into the first element and empties the rest', () => {
    const doc = docOf(`<p>${open(7)}Read <b>the</b> guide${close(7)}</p>`)
    const segs = resolvePreviewMarks(doc)
    setSegmentText(segs.get(7)!, 'Lisez le guide')
    expect(doc.querySelector('p')!.textContent).toBe('Lisez le guide')
    expect(collectSegments(doc).get(7)).toHaveLength(3)
  })
})

it('stripMarks removes the whole mark block only', () => {
  expect(stripMarks(mark(42, 'é ok'))).toBe('é ok')
})
