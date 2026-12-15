import type { ReactNode } from 'react'
import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { TermSuggestPopup } from './TermSuggestPopup'
import type { TermSuggestion } from '@/lib/tiptap-term-suggest'

// The popup is portaled to the body, outside the editor, so it inherits the
// page's direction and nothing else: each of its texts carries its own
// language's direction, like every text in the grid, and the list asks to be
// aligned on the side the typed word starts on — the word's right edge in a
// right-to-left target, where a left-aligned list would open over the text
// before it. Where the popup then lands is Base UI's and floating-ui's, which
// resolve the alignment against the page; the popover stands in here as a
// plain element carrying the alignment this component asked for.
vi.mock('@/components/ui/popover', () => ({
  Popover: ({ open, children }: { open: boolean; children?: ReactNode }) => (open ? <div>{children}</div> : null),
  PopoverContent: ({ align, children, ...rest }: { align?: string; children?: ReactNode; 'data-testid'?: string }) => (
    <div data-align={align} data-testid={rest['data-testid']}>{children}</div>
  ),
}))

const suggestion: TermSuggestion = {
  pos: 1,
  index: 0,
  options: [{ target: 'حساب العميل', source: 'customer account', length: 2, insert: 'حساب العميل' }],
}

function renderPopup(targetLanguage: string, sourceLanguage: string) {
  render(
    <TermSuggestPopup
      suggestion={suggestion}
      anchorRect={() => new DOMRect(120, 40, 0, 18)}
      targetLanguage={targetLanguage}
      sourceLanguage={sourceLanguage}
      onPick={() => {}}
      onClose={() => {}}
    />,
  )
  return screen.getByTestId('term-suggest-popup')
}

describe('TermSuggestPopup text direction', () => {
  it('runs each text in its own language, and aligns on the start of a right-to-left word', () => {
    const popup = renderPopup('ar', 'en')
    const target = screen.getByText('حساب العميل')
    expect(target.getAttribute('dir')).toBe('rtl')
    expect(target.getAttribute('lang')).toBe('ar')
    const source = screen.getByText('customer account')
    expect(source.getAttribute('dir')).toBe('ltr')
    expect(source.getAttribute('lang')).toBe('en')
    expect(popup.dataset.align).toBe('end')
  })

  it('takes each direction from its language, not from the characters', () => {
    // A German target holding Arabic characters stays left to right, a Hebrew
    // source holding Latin ones right to left: the language decides, as
    // `dir="auto"` would not.
    const popup = renderPopup('de', 'he')
    expect(screen.getByText('حساب العميل').getAttribute('dir')).toBe('ltr')
    expect(screen.getByText('customer account').getAttribute('dir')).toBe('rtl')
    expect(popup.dataset.align).toBe('start')
  })

  it('a language the code does not name runs left to right', () => {
    const popup = renderPopup('', '')
    expect(screen.getByText('حساب العميل').getAttribute('dir')).toBe('ltr')
    expect(popup.dataset.align).toBe('start')
  })
})
