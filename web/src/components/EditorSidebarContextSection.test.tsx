import { describe, it, expect, afterEach } from 'vitest'
import { render, screen, cleanup, within } from '@testing-library/react'
import { EditorSidebarContextSection, type SegmentFileContext } from './EditorSidebarContextSection'

afterEach(cleanup)

const none: SegmentFileContext = { string_id: '', context: '', notes: [], file_notes: [], max_length: null }

function show(fileContext: SegmentFileContext | null, targetLength = 0) {
  render(<EditorSidebarContextSection fileContext={fileContext} targetLength={targetLength} open onToggle={() => {}} />)
  return screen.getByTestId('context-section')
}

/** The section's label → value pairs, in order. */
function entries(section: HTMLElement): [string, string][] {
  return within(section).queryAllByRole('term').map(dt => [dt.textContent ?? '', dt.nextElementSibling?.textContent ?? ''])
}

describe('EditorSidebarContextSection', () => {
  it('shows the key, the context, the length against the max length and every note as the file gives them', () => {
    const section = show({ ...none, string_id: 'login.confirm', context: 'menu', notes: ['Button label', 'Keep under\n20 characters'], max_length: 20 }, 12)
    expect(entries(section)).toEqual([
      ['Key', 'login.confirm'],
      ['Context', 'menu'],
      ['Max length', '12 of 20 characters'],
      ['Notes', 'Button labelKeep under\n20 characters'],
    ])
    // Each note keeps its line breaks.
    expect(within(section).getByText(/Keep under/)).toHaveClass('whitespace-pre-wrap')
  })

  it('leaves out what the file does not give', () => {
    const section = show({ ...none, notes: ['Only a note'] })
    expect(entries(section)).toEqual([['Note', 'Only a note']])
  })

  it("shows the notes about the whole file before the string's own", () => {
    const section = show({ ...none, file_notes: ['Checkout pages'], notes: ['Button'] })
    expect(entries(section)).toEqual([
      ['File note', 'Checkout pages'],
      ['Note', 'Button'],
    ])
    cleanup()
    expect(entries(show({ ...none, file_notes: ['A', 'B'] }))).toEqual([['File notes', 'AB']])
  })

  it('shows a max length on its own', () => {
    expect(entries(show({ ...none, max_length: 1 }))).toEqual([['Max length', '0 of 1 character']])
  })

  it('does not mark a translation as long as the limit', () => {
    const section = show({ ...none, max_length: 30 }, 30)
    expect(within(section).getByTestId('context-max-length')).toHaveTextContent('30 of 30 characters')
    expect(within(section).queryByTestId('context-over-limit')).toBeNull()
  })

  it('marks a translation longer than the limit and says by how much', () => {
    const section = show({ ...none, max_length: 30 }, 36)
    expect(within(section).getByTestId('context-max-length')).toHaveTextContent('36 of 30 characters')
    expect(within(section).getByTestId('context-over-limit')).toHaveTextContent('Over by 6')
  })

  it('says so when the file gives nothing for the segment', () => {
    const section = show(none)
    expect(section).toHaveTextContent('The file gives no context for this segment')
    expect(entries(section)).toEqual([])
  })

  it('asks for a segment while none is open', () => {
    expect(show(null)).toHaveTextContent('Select a segment')
  })
})
