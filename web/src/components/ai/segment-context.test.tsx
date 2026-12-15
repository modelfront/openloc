import { describe, expect, it } from 'vitest'
import { documentContextSummary } from './segment-context'

// The engine form says what a prompt sends besides its batch, under the
// prompt picker, so the author sees it without opening the prompt.
describe('documentContextSummary', () => {
  it('names each document context with its segment count', () => {
    expect(documentContextSummary({ document_context: 'none', neighbor_count: 2 })).toBe('Context: batch only')
    expect(documentContextSummary({ document_context: 'neighbors', neighbor_count: 3 })).toBe('Context: nearby segments, 3 on each side')
    expect(documentContextSummary({ document_context: 'file', neighbor_count: 2 })).toBe('Context: max')
  })
  it('treats an unset mode as batch only', () => {
    expect(documentContextSummary({})).toBe('Context: batch only')
  })
})
