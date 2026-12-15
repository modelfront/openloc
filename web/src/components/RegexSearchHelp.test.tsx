import { describe, it, expect, afterEach, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { RegexSearchHelp } from './RegexSearchHelp'
import { QA_REGEX_HELP_PATTERNS, REGEX_HELP_PATTERNS } from '@/lib/regex-help-patterns'

// The cheat sheet is copy-paste material: every row lands in the search box
// verbatim. A row whose pattern doesn't match the text its description
// promises is worse than no row at all, so each one carries a sample it must
// find. The segment search runs them in Go RE2 (internal/editor/
// regex_help_patterns_test.go), the TM search in Postgres
// (entry_search_integration_test.go).
describe('regex cheat sheet', () => {
  it.each(REGEX_HELP_PATTERNS)('$pattern is a working pattern', ({ pattern, sample }) => {
    // The filter bar validates the draft with JavaScript before it is sent;
    // an invalid pattern would throw here and show an error in the UI.
    const re = new RegExp(pattern)
    expect(re.test(sample)).toBe(true)
  })

  it('has no duplicate rows', () => {
    const patterns = REGEX_HELP_PATTERNS.map(p => p.pattern)
    expect(new Set(patterns).size).toBe(patterns.length)
  })
})

describe('RegexSearchHelp popover', () => {
  afterEach(cleanup)

  it('opens as a dialog named by its title and described by its intro', async () => {
    render(<RegexSearchHelp />)
    await userEvent.click(screen.getByTestId('regex-help-trigger'))

    // base-ui wires aria-labelledby / aria-describedby only through
    // PopoverTitle / PopoverDescription — a hand-rolled <p> heading leaves the
    // dialog unnamed for assistive tech.
    const dialog = await screen.findByRole('dialog', { name: 'Regex search' })
    const describedBy = dialog.getAttribute('aria-describedby')
    expect(describedBy).toBeTruthy()
    expect(document.getElementById(describedBy!)?.textContent).toMatch(/^The pattern matches anywhere/)
  })
})

describe('RegexSearchHelp TM variant', () => {
  afterEach(cleanup)

  it('names the Target scope and leaves out the empty-text row', async () => {
    render(<RegexSearchHelp variant="tm" />)
    await userEvent.click(screen.getByTestId('regex-help-trigger'))
    const dialog = await screen.findByRole('dialog', { name: 'Regex search' })
    expect(dialog.textContent).toContain('Both, Source or Target')
    expect(dialog.textContent).toContain('tick Exact')
    expect(dialog.textContent).not.toContain('finds untranslated')
    // The shared rows are still there.
    expect(dialog.textContent).toContain(String.raw`\bserver\b`)
  })
})

describe('RegexSearchHelp QA variant', () => {
  afterEach(cleanup)

  it('shows only rows a QA rule accepts and explains the rule-specific limits', async () => {
    render(<RegexSearchHelp variant="qa" />)
    await userEvent.click(screen.getByTestId('regex-help-trigger'))
    const dialog = await screen.findByRole('dialog', { name: 'Regex patterns' })
    expect(dialog.textContent).toContain('Ignore case')
    expect(dialog.textContent).toContain('no lookahead')
    expect(dialog.textContent).not.toContain('Search in')
    expect(dialog.textContent).not.toContain('(?=.*password)')
    expect(dialog.textContent).not.toContain('^.{0,10}$')
    expect(dialog.textContent).toContain(String.raw`\bserver\b`)
  })

  it('lists no row a QA rule would refuse for matching empty text', () => {
    for (const { pattern } of QA_REGEX_HELP_PATTERNS) {
      expect(new RegExp(pattern).test(''), pattern).toBe(false)
    }
  })
})

describe('segment search cheat sheet', () => {
  // The segment search runs Go RE2, which has no lookahead: such a row would
  // match nothing there.
  it('shows no lookahead row', async () => {
    render(<RegexSearchHelp variant="segments" />)
    await userEvent.click(screen.getByTestId('regex-help-trigger'))
    const dialog = await screen.findByRole('dialog', { name: 'Regex search' })
    expect(dialog.textContent).not.toContain('(?=')
    expect(dialog.textContent).toContain('RE2 syntax')
    cleanup()
  })
})

describe('RegexSearchHelp as the Regex toggle', () => {
  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  // jsdom has no keyboard modality: :focus-visible never matches there. This
  // answers for the browser, which matches it for keyboard focus only (the
  // e2e spec drives the real one).
  const focusVisible = (on: boolean) => {
    const matches = Element.prototype.matches
    vi.spyOn(Element.prototype, 'matches').mockImplementation(function (this: Element, sel: string) {
      return sel === ':focus-visible' ? on : matches.call(this, sel)
    })
  }

  it('a hover shows the card, and a click toggles the option', async () => {
    const user = userEvent.setup()
    const onToggle = vi.fn()
    const { rerender } = render(<RegexSearchHelp variant="names" toggle={{ pressed: false, onToggle, testId: 'regex-toggle' }} />)
    const toggle = screen.getByTestId('regex-toggle')
    expect(toggle).toHaveAttribute('aria-pressed', 'false')
    expect(toggle).toHaveAccessibleName('Use regular expression')

    await user.hover(toggle)
    const card = await screen.findByTestId('regex-help-card')
    expect(card).toHaveTextContent('Regex search')
    expect(card).toHaveTextContent('legal|medical')

    await user.click(toggle)
    expect(onToggle).toHaveBeenCalledWith(true)
    rerender(<RegexSearchHelp variant="names" toggle={{ pressed: true, onToggle, testId: 'regex-toggle' }} />)
    expect(screen.getByTestId('regex-toggle')).toHaveAttribute('aria-pressed', 'true')
  })

  it('keyboard focus opens the card; Enter toggles', async () => {
    const user = userEvent.setup()
    const onToggle = vi.fn()
    render(<RegexSearchHelp variant="names" toggle={{ pressed: false, onToggle, testId: 'regex-toggle' }} />)
    focusVisible(true)

    await user.tab()
    expect(screen.getByTestId('regex-toggle')).toHaveFocus()
    expect(await screen.findByTestId('regex-help-card')).toHaveTextContent('Regex search')
    // The card does not take the focus, so Enter still reaches the toggle,
    // and toggling leaves the card open.
    expect(screen.getByTestId('regex-toggle')).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(onToggle).toHaveBeenCalledWith(true)
    expect(screen.getByTestId('regex-help-card')).toBeInTheDocument()
  })

  it('focus that does not come from the keyboard does not open the card', async () => {
    render(<RegexSearchHelp variant="names" toggle={{ pressed: false, onToggle: vi.fn(), testId: 'regex-toggle' }} />)
    // Focus coming back with the window, after a mouse click, is not :focus-visible.
    focusVisible(false)
    act(() => { screen.getByTestId('regex-toggle').focus() })
    await act(async () => { await new Promise(r => setTimeout(r, 300)) })
    expect(screen.queryByTestId('regex-help-card')).not.toBeInTheDocument()
  })

  it('a tap opens the card as well as toggling, since touch has no hover', async () => {
    const onToggle = vi.fn()
    render(<RegexSearchHelp variant="names" toggle={{ pressed: false, onToggle, testId: 'regex-toggle' }} />)
    const toggle = screen.getByTestId('regex-toggle')
    fireEvent.pointerDown(toggle, { pointerType: 'touch' })
    fireEvent.click(toggle)

    expect(onToggle).toHaveBeenCalledWith(true)
    expect(await screen.findByTestId('regex-help-card')).toHaveTextContent('Regex search')
  })

  it('a click alone does not open the card', async () => {
    const onToggle = vi.fn()
    render(<RegexSearchHelp variant="names" toggle={{ pressed: false, onToggle, testId: 'regex-toggle' }} />)
    fireEvent.click(screen.getByTestId('regex-toggle'))
    await act(async () => { await new Promise(r => setTimeout(r, 300)) })
    expect(onToggle).toHaveBeenCalledWith(true)
    expect(screen.queryByTestId('regex-help-card')).not.toBeInTheDocument()
  })
})
