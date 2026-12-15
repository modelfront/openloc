import { describe, it, expect, vi } from 'vitest'
import { decodeBase64, renderDocx } from './render-docx'
import { previewSrcDoc } from '@/lib/preview-sanitize'

// docx-preview parses the file, then renders it to its styles and pages.
vi.mock('docx-preview', () => ({
  parseAsync: vi.fn(async () => ({ parts: [] })),
  renderDocument: vi.fn(async () => {
    const style = document.createElement('style')
    style.textContent = '.docx{color:black}'
    const page = document.createElement('p')
    page.textContent = 'Word text'
    return [style, page]
  }),
}))

describe('renderDocx', () => {
  it('renders the file and keeps the frame policy and the highlight styles in the head', async () => {
    const doc = new DOMParser().parseFromString(previewSrcDoc(), 'text/html')
    await renderDocx(doc, decodeBase64('AA=='))
    expect(doc.body.textContent).toContain('Word text')
    expect(doc.head.querySelector('meta[http-equiv="Content-Security-Policy"]')).not.toBeNull()
    expect([...doc.head.querySelectorAll('style')].some(s => s.textContent?.includes('.ol-active'))).toBe(true)
    // The Word file's own styles still apply.
    expect([...doc.querySelectorAll('style')].some(s => s.textContent?.includes('.docx'))).toBe(true)
  })
})

it('decodeBase64 gives the bytes', () => {
  expect([...decodeBase64('AAEC')]).toEqual([0, 1, 2])
})
