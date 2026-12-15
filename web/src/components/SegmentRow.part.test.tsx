// A row outside the linguist's part of a split task: read-only, with the reason.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, screen } from '@testing-library/react'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')
vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  lookupTerms: vi.fn().mockResolvedValue([]),
  runTranslationQA: vi.fn().mockResolvedValue([]),
}))

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

const v1 = rowTranslation({ id: 802, active_text: 'Hallo Welt' })
const reason = "This segment isn't in your part of the split."
afterEach(cleanup)

describe('SegmentRow — a row outside the linguist\'s part', () => {
  it('the open row says why it is read-only', () => {
    renderSegmentRow({ translation: v1, readOnly: true, partLock: reason })
    expect(screen.getByTestId('segment-part-notice')).toHaveTextContent(reason)
    expect(screen.getByTestId('segment-part-icon')).toBeInTheDocument()
  })

  it('a closed row shows only the icon', () => {
    renderSegmentRow({ translation: v1, readOnly: true, partLock: reason, isActive: false })
    expect(screen.getByTestId('segment-part-icon')).toBeInTheDocument()
    expect(screen.queryByTestId('segment-part-notice')).toBeNull()
  })
})
