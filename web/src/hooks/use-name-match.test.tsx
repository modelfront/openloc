import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { createNameRegexWorker, type NameRegexResponse } from '../lib/name-regex-worker'
import { InlineNameRegexWorker, SilentNameRegexWorker, StuckNameRegexWorker } from '../test/inline-name-regex-worker'
import { NAME_REGEX_START_LIMIT_MS, NAME_REGEX_TIME_LIMIT_MS, useNameMatch } from './use-name-match'

const rows = [{ name: 'Legal EN-DE' }, { name: 'Médical FR' }, { name: 'Marketing 2026' }]
const keep = (match: ((name: string) => boolean) | undefined) => match && rows.map(r => r.name).filter(match)

function useWorkers<W extends InlineNameRegexWorker>(make: () => W): W[] {
  const made: W[] = []
  vi.mocked(createNameRegexWorker).mockImplementation(() => {
    const w = make()
    made.push(w)
    return w
  })
  return made
}

afterEach(() => {
  vi.useRealTimers()
  vi.mocked(createNameRegexWorker).mockImplementation(() => new InlineNameRegexWorker())
})

describe('useNameMatch', () => {
  it('without Regex, is the plain name search and starts no worker', () => {
    const workers = useWorkers(() => new InlineNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, 'medical', false))
    expect(keep(result.current.match)).toEqual(['Médical FR'])
    expect(result.current.error).toBeNull()
    expect(workers).toHaveLength(0)
  })

  it('with Regex, matches in the worker, and is undefined until it answers', async () => {
    const workers = useWorkers(() => new InlineNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, '^(legal|medical)', true))
    expect(result.current.match).toBeUndefined()

    await waitFor(() => expect(keep(result.current.match)).toEqual(['Legal EN-DE', 'Médical FR']))
    expect(result.current.error).toBeNull()
    expect(workers[0].requests[0]).toMatchObject({ pattern: '^(legal|medical)', names: ['Legal EN-DE', 'Médical FR', 'Marketing 2026'] })
  })

  it('a pattern that does not compile matches nothing and starts no worker', () => {
    const workers = useWorkers(() => new InlineNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, '(legal', true))
    expect(keep(result.current.match)).toEqual([])
    expect(result.current.error?.summary).toBe('Invalid regular expression')
    expect(workers).toHaveLength(0)
  })

  it('stops a pattern that runs past the time limit and says so', () => {
    vi.useFakeTimers()
    const workers = useWorkers(() => new StuckNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, '(.|.)*#$', true))
    act(() => { vi.advanceTimersByTime(0) }) // the worker starts the request

    act(() => { vi.advanceTimersByTime(NAME_REGEX_TIME_LIMIT_MS - 1) })
    expect(result.current.match).toBeUndefined()
    expect(workers[0].terminated).toBe(false)

    act(() => { vi.advanceTimersByTime(1) })
    expect(workers[0].terminated).toBe(true)
    expect(keep(result.current.match)).toEqual([])
    expect(result.current.error?.summary).toBe('Pattern too slow')
  })

  it('the time limit starts when the worker starts, not while it loads', () => {
    vi.useFakeTimers()
    const workers = useWorkers(() => new SilentNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, 'legal', true))
    const id = workers[0].requests[0].id

    act(() => { vi.advanceTimersByTime(NAME_REGEX_TIME_LIMIT_MS * 3) })
    expect(result.current.error).toBeNull()
    act(() => { workers[0].send({ id, done: false }) })
    act(() => { workers[0].send({ id, done: true, matches: [true, false, false] }) })

    expect(keep(result.current.match)).toEqual(['Legal EN-DE'])
    expect(result.current.error).toBeNull()
  })

  it('a worker that never starts, or fails to load, says the search is unavailable', () => {
    vi.useFakeTimers()
    const workers = useWorkers(() => new SilentNameRegexWorker())
    const first = renderHook(() => useNameMatch(rows, 'legal', true))
    act(() => { vi.advanceTimersByTime(NAME_REGEX_START_LIMIT_MS) })
    expect(workers[0].terminated).toBe(true)
    expect(keep(first.result.current.match)).toEqual([])
    expect(first.result.current.error?.summary).toBe('Regex search unavailable')

    const second = renderHook(() => useNameMatch(rows, 'legal', true))
    act(() => { workers[1].onerror?.(new ErrorEvent('error')) })
    expect(workers[1].terminated).toBe(true)
    expect(second.result.current.error?.summary).toBe('Regex search unavailable')
  })

  it('a long list that keeps reporting progress is not cut off', () => {
    vi.useFakeTimers()
    const workers = useWorkers(() => new StuckNameRegexWorker())
    const { result } = renderHook(() => useNameMatch(rows, 'legal', true))
    const answer = (msg: NameRegexResponse) => act(() => { workers[0].onmessage?.({ data: msg } as MessageEvent<NameRegexResponse>) })
    const id = workers[0].requests[0].id

    for (let chunk = 0; chunk < 3; chunk++) {
      act(() => { vi.advanceTimersByTime(NAME_REGEX_TIME_LIMIT_MS - 100) })
      answer({ id, done: false })
    }
    act(() => { vi.advanceTimersByTime(NAME_REGEX_TIME_LIMIT_MS - 100) })
    answer({ id, done: true, matches: [true, false, false] })

    expect(workers[0].terminated).toBe(false)
    expect(keep(result.current.match)).toEqual(['Legal EN-DE'])
    expect(result.current.error).toBeNull()
  })

  it('a new pattern does not queue behind a busy worker: the busy one is stopped', async () => {
    let made = 0
    const workers = useWorkers((): InlineNameRegexWorker => made++ === 0 ? new StuckNameRegexWorker() : new InlineNameRegexWorker())
    const { result, rerender } = renderHook(({ q }) => useNameMatch(rows, q, true), { initialProps: { q: '(.|.)*#$' } })
    expect(workers).toHaveLength(1)

    rerender({ q: '2026$' })
    expect(workers[0].terminated).toBe(true)
    await waitFor(() => expect(keep(result.current.match)).toEqual(['Marketing 2026']))
    expect(result.current.error).toBeNull()
  })

  it('keeps the last answer while the next pattern is checked', async () => {
    useWorkers(() => new InlineNameRegexWorker())
    const { result, rerender } = renderHook(({ q }) => useNameMatch(rows, q, true), { initialProps: { q: 'legal' } })
    await waitFor(() => expect(keep(result.current.match)).toEqual(['Legal EN-DE']))

    rerender({ q: 'legal|2026' })
    expect(keep(result.current.match)).toEqual(['Legal EN-DE'])
    await waitFor(() => expect(keep(result.current.match)).toEqual(['Legal EN-DE', 'Marketing 2026']))
  })

  it('stops its worker on unmount', async () => {
    const workers = useWorkers(() => new InlineNameRegexWorker())
    const { result, unmount } = renderHook(() => useNameMatch(rows, 'legal', true))
    await waitFor(() => expect(result.current.match).toBeDefined())
    unmount()
    expect(workers[0].terminated).toBe(true)
  })
})
