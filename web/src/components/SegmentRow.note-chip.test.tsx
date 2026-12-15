// A segment with notes from the source file shows a grey note chip in the
// extras column; the row's own click opens it and the sidebar's Context
// section, so the chip only explains itself.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

import { SegmentRow } from './SegmentRow'
import type { Segment, Translation } from '../api'

const base: Segment = {
  id: 1, file_id: 11, source_text: 'Hello world', segment_key: null, context: '', string_id: '', notes: [], file_notes: [], max_length: null, position: 0, word_count: 2,
}
const translation: Translation = {
  id: 99, segment_id: 1, target_language: 'de', status: 'approved', tm_match_percent: null,
  predict_outcome: { predict_outcome: '', valid: false }, active_text: 'Hallo Welt', edited_by: null,
  updated_at: '2026-10-01T10:00:00Z',
}

function renderRow(segment: Segment) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const { container } = render(
    <QueryClientProvider client={qc}>
      <SegmentRow
        segment={segment}
        translation={translation}
        number="1"
        jobId={7}
        fileId={11}
        projectId={null}
        targetLanguage="de"
        sourceLanguage="en"
        isActive={false}
        onActivate={() => {}}
        onNavigate={() => {}}
        onDeactivate={() => {}}
        dirtyRef={{ current: false }}
        insertRef={{ current: { selectAndReplace: () => {}, selectTerm: () => {} } }}
        flushDraftRef={{ current: async () => {} }}
        readOnly={false}
        qaIssues={[]}
        inClearWindow={false}
      />
    </QueryClientProvider>,
  )
  return container
}

afterEach(cleanup)

describe('SegmentRow note chip', () => {
  it('shows on a segment with notes, with a tooltip that says where to read them', async () => {
    renderRow({ ...base, notes: ['Shown on the checkout button'] })
    const chip = screen.getByTestId('segment-note-indicator')
    // The note text itself is read in the Context section, not on the row.
    expect(screen.queryByText('Shown on the checkout button')).toBeNull()
    await userEvent.hover(chip)
    expect(await screen.findByText('Note from the file — open the segment to read it', {}, { timeout: 3000 })).toBeTruthy()
  })

  it('is absent, and the extras cell keeps no padding, on a segment without notes', () => {
    const container = renderRow(base)
    expect(screen.queryByTestId('segment-note-indicator')).toBeNull()
    expect(container.querySelector('.segment-cell.px-2.text-xs')).toBeNull()
  })

  it('is absent on a segment whose only notes are about the whole file', () => {
    // A file note reaches every row of its file; the chip marks a string's own notes.
    const container = renderRow({ ...base, file_notes: ['Checkout pages'] })
    expect(screen.queryByTestId('segment-note-indicator')).toBeNull()
    expect(container.querySelector('.segment-cell.px-2.text-xs')).toBeNull()
  })

  it('pads the extras cell when the note chip is its only item', () => {
    const container = renderRow({ ...base, notes: ['x'] })
    expect(container.querySelector('.segment-cell.px-2.text-xs')).not.toBeNull()
  })
})
