import { describe, it, expect } from 'vitest'
import { PREVIEW_CSP, previewSrcDoc } from './preview-sanitize'

const parse = (html: string) => new DOMParser().parseFromString(html, 'text/html')

describe('previewSrcDoc', () => {
  it('puts the policy first in the head, and the preview styles after the document own', () => {
    const doc = parse(previewSrcDoc('<html><head><style>p{color:red}</style></head><body><p>Hi</p></body></html>'))
    const first = doc.head.firstElementChild!
    expect(first.getAttribute('http-equiv')).toBe('Content-Security-Policy')
    expect(first.getAttribute('content')).toBe(PREVIEW_CSP)
    const styles = [...doc.head.querySelectorAll('style')].map(s => s.textContent)
    expect(styles[0]).toBe('p{color:red}')
    expect(styles[styles.length - 1]).toContain('.ol-active')
  })

  it('removes script, handlers, frames, base, refresh and form actions', () => {
    const out = previewSrcDoc(`<html><head><base href="https://example.com/"><meta http-equiv="refresh" content="0;url=https://example.com"><script>alert(1)</script></head>
      <body onload="alert(2)"><a href="javascript:alert(3)" target="_blank">x</a><iframe src="https://example.com"></iframe>
      <form action="https://example.com"><input></form><img src="x" srcset="y 2x" onerror="alert(4)"></body></html>`)
    for (const bad of ['<script', 'alert(', '<base', 'refresh', '<iframe', 'javascript:', 'target=', 'srcset', '<form', 'onerror', 'onload']) {
      expect(out).not.toContain(bad)
    }
  })

  it('keeps segment ids and marks for the resolver', () => {
    const out = previewSrcDoc('<table><tr><td data-seg="3">A</td></tr></table>')
    expect(out).toContain('data-seg="3"')
    expect(out).toContain('A')
  })

  it('makes an empty document for the Word renderer to fill', () => {
    const doc = parse(previewSrcDoc())
    expect(doc.body.childNodes).toHaveLength(0)
    expect(doc.head.querySelector('meta[http-equiv]')).not.toBeNull()
  })
})
