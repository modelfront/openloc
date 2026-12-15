import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { LLMCallDetail } from './LLMCallDetail'
import type { LLMDebugEntry } from '@/api'

function entry(over: Partial<LLMDebugEntry>): LLMDebugEntry {
  return {
    time: '2026-11-11T00:00:00Z', kind: 'mt', provider: 'claude', url: 'https://api.example.com/v1/messages',
    status: 200, duration_ms: 1, request_body: '{}', response_body: '{}', system: 'sys', user: '[{"id":"1"}]',
    ...over,
  } as LLMDebugEntry
}

// The read-only context and the batch are shown apart, so a reader sees which
// segments the model was asked about.
describe('LLMCallDetail', () => {
  it('shows the context and the batch as two blocks', () => {
    render(<LLMCallDetail entry={entry({ context: '{"document_context":[]}' })} />)
    expect(screen.getByText('Document context')).toBeInTheDocument()
    expect(screen.getByText('Batch')).toBeInTheDocument()
    expect(screen.queryByText('User message')).toBeNull()
  })

  it('keeps one user message block when the call carried no context', () => {
    render(<LLMCallDetail entry={entry({})} />)
    expect(screen.getByText('User message')).toBeInTheDocument()
    expect(screen.queryByText('Document context')).toBeNull()
  })
})
