// The Terminology panel's ✓ and ⚠ for text written without spaces: no state
// while the word segmenter loads, then the right one, although the memoized
// panel gets no new props.
import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import EditorSidebar from './EditorSidebar'
import type { TermLookupResult } from '../api'
import { isWordSegReady } from '../lib/word-boundary'
import { TM_LOOKUP_DEBOUNCE_MS } from '../hooks/useTMMatches'
import { loadWordSegFromDisk } from '../test/wordseg'

vi.mock('../api', () => ({
  getTMMatches: vi.fn().mockResolvedValue([]),
  getMTPreview: vi.fn().mockResolvedValue({ text: '' }),
  getJob: vi.fn().mockResolvedValue({ id: 1, project_id: 1, pipeline_status: 'completed' }),
  ignoreQAFinding: vi.fn(),
  unignoreQAFinding: vi.fn(),
}))
vi.mock('./CommentPanel', () => ({ default: () => <div /> }))

afterEach(cleanup)

const row = (id: number, over: Partial<TermLookupResult>): TermLookupResult => ({
  id, concept_id: id, source_term: 'window', target_term: 'ウィンドウ', mt_translation: '', status: 'approved',
  notes: '', domain: '', term_base_id: 1, term_base_name: 'TB', priority: 0, ...over,
})

function renderSidebar(terms: TermLookupResult[], sourceText: string, editText: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <EditorSidebar jobId={1} translationId={42} sourceText={sourceText} editText={editText} terms={terms}
        onInsertMatch={vi.fn()} onTermClick={vi.fn()} onClose={vi.fn()} />
    </QueryClientProvider>,
  )
}

const state = (source: string) =>
  screen.getAllByTestId('term-row').find(r => r.textContent?.includes(source))!.dataset.termState

describe('EditorSidebar — terms in text without spaces', () => {
  it('shows no ✓ or ⚠ until the segmenter loads, then the real state', async () => {
    renderSidebar([
      row(1, {}),
      row(2, { source_term: 'save', target_term: '保存', status: 'forbidden' }),
      row(3, { source_term: 'size', target_term: 'サイズ' }),
      row(4, { source_term: 'table', target_term: 'テーブル' }),
    ], 'Save the window size', '新しいウィンドウを開いてサイズを保存する')

    expect(isWordSegReady()).toBe(false)
    expect(state('window')).toBe('pending')
    expect(state('save')).toBe('pending')
    expect(state('size')).toBe('pending')
    // The source has no "table": nothing to check, with or without the segmenter.
    expect(state('table')).toBe('absent')
    expect(screen.queryByText('Approved · applied')).toBeNull()
    expect(screen.queryByLabelText('forbidden term in use')).toBeNull()

    // Let the panel settle: its queries answer, and it re-sets its debounced
    // source once TM_LOOKUP_DEBOUNCE_MS after mounting. After that only the
    // segmenter's ready signal can re-render it.
    await screen.findByText('No MT available')
    await act(() => new Promise(resolve => setTimeout(resolve, TM_LOOKUP_DEBOUNCE_MS + 50)))
    expect(state('window')).toBe('pending')

    await act(() => loadWordSegFromDisk())

    expect(state('window')).toBe('satisfied')
    expect(state('size')).toBe('satisfied')
    expect(state('save')).toBe('forbidden-used')
    expect(screen.getAllByText('Approved · applied')).toHaveLength(2)
    expect(screen.getByLabelText('forbidden term in use')).toBeInTheDocument()
  })

  it('marks a term the target has only inside a compound as missing', async () => {
    await loadWordSegFromDisk()
    renderSidebar([row(1, {})], 'Change the window size', 'ウィンドウサイズを変更')
    expect(state('window')).toBe('missing')
    expect(screen.queryByText('Approved · applied')).toBeNull()
  })
})
