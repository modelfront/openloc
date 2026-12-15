// Find and replace in an editor opened on a filtered view task names the task,
// and the server keeps the search to its rows; with no task the URL is the
// job's own (internal/translation/handler_find_replace.go).
import { describe, it, expect, vi, beforeEach } from 'vitest'

const mockRequest = vi.fn()
vi.mock('./request', () => ({
  request: (...a: unknown[]) => mockRequest(...a),
  getToken: () => null,
  BASE: '/api',
}))

import { findMatches, findReplace } from './projects'

const url = () => String(mockRequest.mock.calls[0][0])

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { matches: 0, segments: 0, translation_ids: [], changed: [], file_id: 1 } })
})

describe('find and replace on a view task', () => {
  it('names the task on find and on replace all', async () => {
    await findMatches(3, 'Wort', { caseSensitive: false, includeLocked: false, viewTaskIds: [9] })
    expect(url()).toBe('/jobs/3/find-replace?view_task=9')
    mockRequest.mockClear()
    await findReplace(3, 'Wort', 'Satz', { caseSensitive: false, includeLocked: false, viewTaskIds: [9, 12] })
    expect(url()).toBe('/jobs/3/find-replace?view_task=9,12')
  })
  it('uses the job alone with no task', async () => {
    await findMatches(3, 'Wort', { caseSensitive: false, includeLocked: false })
    expect(url()).toBe('/jobs/3/find-replace')
  })
})
