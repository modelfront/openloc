// The editor's find names the filtered view tasks the editor lists, so the
// server keeps the search to their rows; an editor with none (the
// single-file editor) names none.
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { act, renderHook } from '@testing-library/react'

const mockRequest = vi.fn()
vi.mock('../api/request', async importOriginal => ({
  ...(await importOriginal<typeof import('../api/request')>()),
  request: (...a: unknown[]) => mockRequest(...a),
}))

import { useFindReplace, type FindReplaceOptions } from './useFindReplace'

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { matches: 0, segments: 0, translation_ids: [] } })
})

const options = (viewTaskIds?: number[]): FindReplaceOptions => ({
  jobs: { jobIds: [3], jobOf: () => 3, viewTaskIds },
  search: { searchText: 'Wort', searchSource: false, searchTarget: true, caseSensitive: false, useRegex: false },
  onSearchChange: vi.fn(), onHighlight: vi.fn(), onScrollToTranslation: vi.fn(), onDeactivate: vi.fn(), onComplete: vi.fn(),
})

describe('useFindReplace in a view', () => {
  it("names the editor's view tasks on each request", async () => {
    const { result } = renderHook(() => useFindReplace(options([9, 12])))
    await act(() => result.current.doFindAll())
    expect(String(mockRequest.mock.calls[0][0])).toBe('/jobs/3/find-replace?view_task=9,12')
  })
  it('names none in an editor with no task', async () => {
    const { result } = renderHook(() => useFindReplace(options()))
    await act(() => result.current.doFindAll())
    expect(String(mockRequest.mock.calls[0][0])).toBe('/jobs/3/find-replace')
  })
})
