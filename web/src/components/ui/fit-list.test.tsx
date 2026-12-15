import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { FitList } from './fit-list'

// jsdom lays nothing out: give the row a width and each name 30px.
function stubSize(prop: 'clientWidth' | 'offsetWidth', px: number) {
  const original = Object.getOwnPropertyDescriptor(HTMLElement.prototype, prop)
  Object.defineProperty(HTMLElement.prototype, prop, { configurable: true, get: () => px })
  return () => {
    if (original) Object.defineProperty(HTMLElement.prototype, prop, original)
    else delete (HTMLElement.prototype as unknown as Record<string, unknown>)[prop]
  }
}

const names = ['a.docx', 'b.docx', 'c.docx', 'd.docx', 'e.docx']

function shown(width: number) {
  const undo = [stubSize('clientWidth', width), stubSize('offsetWidth', 30)]
  try {
    render(<FitList items={names} data-testid="list" />)
    const list = screen.getByTestId('list')
    // The visible text, not the hidden measuring copy.
    return list.children[1].textContent + (list.children[2]?.textContent ? ` ${list.children[2].textContent}` : '')
  } finally {
    undo.forEach(f => f())
  }
}

afterEach(cleanup)

describe('FitList', () => {
  it('shows as many names as fit, keeping room for the +N chip', () => {
    // 100px: two names (60px) and the chip's 40px.
    expect(shown(100)).toBe('a.docx, b.docx +3')
  })

  it('shows every name and no chip when all fit', () => {
    expect(shown(1000)).toBe('a.docx, b.docx, c.docx, d.docx, e.docx')
  })

  it('always shows the first name, even when nothing fits', () => {
    expect(shown(10)).toBe('a.docx +4')
  })

  it('shows every name before the row is laid out', () => {
    render(<FitList items={names} data-testid="list" />)
    expect(screen.getByTestId('list').children[1]).toHaveTextContent('a.docx, b.docx, c.docx, d.docx, e.docx')
  })
})
