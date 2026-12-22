// A term the person inserts from the Resources panel tells the server, which
// counts it as a use of terms in the organization's feature use. The term
// lookups the row makes on its own count nothing.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, cleanup, waitFor } from '@testing-library/react'

vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')
const markTermInserted = vi.fn()
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    lookupTerms: vi.fn().mockResolvedValue([]),
    runTranslationQA: vi.fn().mockResolvedValue([]),
    markTermInserted: (jobId: number) => markTermInserted(jobId),
  }
})

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

afterEach(() => { cleanup(); markTermInserted.mockClear() })

describe('SegmentRow — a term inserted from the Resources panel', () => {
  it('tells the server once, for the row\'s job', async () => {
    const r = renderSegmentRow({ translation: rowTranslation({ active_text: 'Setzen Sie Ihr password zurück.' }) })
    await waitFor(() => expect(r.insertRef.current.confirm).toBeTypeOf('function'))
    expect(markTermInserted).not.toHaveBeenCalled()

    act(() => r.insertRef.current.selectAndReplace('password', 'Passwort'))

    expect(markTermInserted).toHaveBeenCalledTimes(1)
    expect(markTermInserted).toHaveBeenCalledWith(7)
  })
})
