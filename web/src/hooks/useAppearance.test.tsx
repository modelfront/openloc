import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useAppearance, useEventTheme } from './useAppearance'
import { getAppearance, updateAppearance } from '../api/appearance'
import { cacheAppearance } from '../lib/palettes'
import { queryKeys } from '../lib/query-keys'
import { toast } from 'sonner'

vi.mock('../api/appearance', () => ({ getAppearance: vi.fn(), updateAppearance: vi.fn() }))
vi.mock('sonner', () => ({ toast: { error: vi.fn() } }))

const saved = { light_palette: 'mist', dark_palette: 'graphite', event_palette: 'halloween', custom_palettes: [] }

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return { qc, wrapper }
}

beforeEach(() => {
  localStorage.clear()
  vi.mocked(getAppearance).mockReset()
  vi.mocked(updateAppearance).mockReset()
  vi.mocked(toast.error).mockClear()
})

describe('useAppearance, signed out', () => {
  // A signed-out page has no session: a request would come back 401 and send
  // the page to the login.
  it('reads the copy saved in this browser and leaves the event theme without calling the server', async () => {
    cacheAppearance(saved)
    const { qc, wrapper } = setup()
    const { result } = renderHook(() => ({ a: useAppearance({ anonymous: true }), event: useEventTheme() }), { wrapper })
    expect(result.current.a.appearance.event_palette).toBe('halloween')
    expect(result.current.event?.id).toBe('halloween')

    act(() => result.current.a.leaveEventTheme())

    expect(getAppearance).not.toHaveBeenCalled()
    expect(updateAppearance).not.toHaveBeenCalled()
    expect(qc.getQueryData(queryKeys.appearance.current)).toMatchObject({ event_palette: '', light_palette: 'mist' })
    await waitFor(() => expect(result.current.event).toBeNull())
  })
})

describe('useAppearance, saving', () => {
  it('saves an event theme that no longer exists as none, so the server accepts the save', async () => {
    vi.mocked(updateAppearance).mockImplementation(async a => a)
    const { qc, wrapper } = setup()
    qc.setQueryData(queryKeys.appearance.current, { ...saved, event_palette: 'retired-theme' })
    const { result } = renderHook(() => useAppearance(), { wrapper })
    act(() => result.current.save({ ...result.current.appearance, dark_palette: 'dim' }))
    await waitFor(() => expect(updateAppearance).toHaveBeenCalled())
    expect(vi.mocked(updateAppearance).mock.calls[0][0]).toMatchObject({ dark_palette: 'dim', event_palette: '' })
  })
})

describe('useAppearance, signed in, when the read failed', () => {
  // The server answers a failed read with an error, never defaults; a save
  // from the defaults would overwrite the row it could not read.
  it('saves nothing, so the defaults never go over the stored row', async () => {
    vi.mocked(getAppearance).mockRejectedValue(new Error('500'))
    const { wrapper } = setup()
    const { result } = renderHook(() => useAppearance(), { wrapper })
    await waitFor(() => expect(result.current.loadError).toBeTruthy())
    expect(result.current.loaded).toBe(false)
    let sent: boolean | undefined
    act(() => { sent = result.current.save({ ...result.current.appearance, dark_palette: 'graphite' }) })
    expect(sent).toBe(false)
    act(() => { sent = result.current.leaveEventTheme() })
    expect(sent).toBe(false)
    expect(vi.mocked(toast.error).mock.calls).toEqual([
      ["Your appearance settings aren't loaded, so nothing was saved. Reload the page and try again."],
      ["Your appearance settings aren't loaded, so nothing was saved. Reload the page and try again."],
    ])
    expect(updateAppearance).not.toHaveBeenCalled()
  })

  // Settings' Retry: a second read that works brings the stored row back.
  it('reload reads again and brings the stored appearance back', async () => {
    const row = { ...saved, event_palette: '', event_auto: true, event_auto_off: '' }
    vi.mocked(getAppearance).mockRejectedValueOnce(new Error('500')).mockResolvedValueOnce(row)
    const { wrapper } = setup()
    const { result } = renderHook(() => useAppearance(), { wrapper })
    await waitFor(() => expect(result.current.loadError).toBeTruthy())
    act(() => result.current.reload())
    await waitFor(() => expect(result.current.loaded).toBe(true))
    expect(result.current.appearance).toEqual(row)
    expect(result.current.loadError).toBeNull()
  })
})

describe('useAppearance, saveConfirmed', () => {
  const loaded = () => {
    const { qc, wrapper } = setup()
    qc.setQueryData(queryKeys.appearance.current, { ...saved, event_palette: '', event_auto: false, event_auto_off: '' })
    return renderHook(() => useAppearance(), { wrapper })
  }

  it('resolves true once the server has the save', async () => {
    vi.mocked(updateAppearance).mockImplementation(async a => a)
    const { result } = loaded()
    let ok: boolean | undefined
    await act(async () => { ok = await result.current.saveConfirmed({ ...result.current.appearance, dark_palette: 'dim' }) })
    expect(ok).toBe(true)
    expect(vi.mocked(updateAppearance).mock.calls[0][0]).toMatchObject({ dark_palette: 'dim' })
  })

  it('resolves false when the server refuses the save', async () => {
    vi.mocked(updateAppearance).mockRejectedValue(new Error('500'))
    const { result } = loaded()
    let ok: boolean | undefined
    await act(async () => { ok = await result.current.saveConfirmed({ ...result.current.appearance, dark_palette: 'dim' }) })
    expect(ok).toBe(false)
    expect(updateAppearance).toHaveBeenCalled()
  })

  it('resolves false without sending when the appearance did not load', async () => {
    vi.mocked(getAppearance).mockRejectedValue(new Error('500'))
    const { wrapper } = setup()
    const { result } = renderHook(() => useAppearance(), { wrapper })
    await waitFor(() => expect(getAppearance).toHaveBeenCalled())
    let ok: boolean | undefined
    await act(async () => { ok = await result.current.saveConfirmed({ ...result.current.appearance, dark_palette: 'dim' }) })
    expect(ok).toBe(false)
    expect(updateAppearance).not.toHaveBeenCalled()
  })
})

describe('useAppearance, turning off an event theme on its days', () => {
  afterEach(() => { vi.useRealTimers() })

  it('records the occurrence, so it stays off until its next days', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 9, 30, 12))
    vi.mocked(updateAppearance).mockImplementation(async a => a)
    const { qc, wrapper } = setup()
    qc.setQueryData(queryKeys.appearance.current, { ...saved, event_palette: '', event_auto: true, event_auto_off: '' })
    const { result } = renderHook(() => useAppearance(), { wrapper })
    act(() => result.current.leaveEventTheme())
    await waitFor(() => expect(updateAppearance).toHaveBeenCalled())
    expect(vi.mocked(updateAppearance).mock.calls[0][0]).toMatchObject({ event_palette: '', event_auto_off: 'halloween:2026' })
  })
})

describe('useEventTheme', () => {
  afterEach(() => { vi.useRealTimers() })

  it('never fetches, and follows what is in the query cache', async () => {
    // A day with no event theme on it.
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 5, 15, 12))
    const { qc, wrapper } = setup()
    const { result } = renderHook(() => useEventTheme(), { wrapper })
    expect(result.current).toBeNull()
    act(() => { qc.setQueryData(queryKeys.appearance.current, saved) })
    await waitFor(() => expect(result.current?.id).toBe('halloween'))
    expect(getAppearance).not.toHaveBeenCalled()
  })
})
