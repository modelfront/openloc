// When the editor downloads the word segmenter: at once for a project in a
// language written without spaces, otherwise at the first such letter it
// shows, and never for text that does not need it. Each test gets a fresh
// loader (vi.resetModules), and the download is served the real file.
import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { WORDSEG_WASM_PATH } from '../test/wordseg'

const { toast, notify } = vi.hoisted(() => ({ toast: { warning: vi.fn() }, notify: vi.fn() }))
vi.mock('sonner', () => ({ toast }))
vi.mock('../lib/errtrack', () => ({ notify }))

const wasm = readFileSync(WORDSEG_WASM_PATH)

async function freshLoader() {
  vi.resetModules()
  return {
    ...(await import('./useWordSeg')),
    ...(await import('../lib/word-boundary')),
    ...(await import('../lib/lazy-reload')),
    ...(await import('../lib/wordseg-wasm')),
  }
}

// Downloads of the WASM file. A download starts a step after its load (the
// file's URL is in a chunk of its own), so a check that a render starts no
// download, or no second one, reads the load state instead.
const wasmRequests = () => vi.mocked(fetch).mock.calls.filter(([url]) => String(url).includes('wordseg')).length

beforeEach(() => {
  toast.warning.mockClear()
  notify.mockClear()
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () =>
    new Response(wasm, { headers: { 'Content-Type': 'application/wasm' } }))
})

afterEach(() => vi.restoreAllMocks())

describe('useWordSegForLanguages', () => {
  it('downloads nothing for a project in languages written with spaces', async () => {
    const { useWordSegForLanguages, isWordSegReady, wordSegStarted } = await freshLoader()
    renderHook(() => useWordSegForLanguages('en', 'ko'))
    expect(wordSegStarted()).toBe(false)
    expect(isWordSegReady()).toBe(false)
  })

  it('loads the segmenter when the source or target is ja, zh, th, lo, km or my', async () => {
    const { useWordSegForLanguages, useWordSegReady } = await freshLoader()
    renderHook(() => useWordSegForLanguages('en-US', 'ja-JP'))
    const ready = renderHook(() => useWordSegReady())
    expect(ready.result.current).toBe(false)
    await waitFor(() => expect(ready.result.current).toBe(true))
    expect(wasmRequests()).toBe(1)
  })
})

describe('useWordSegForText', () => {
  it('waits for a letter of a script written without spaces', async () => {
    const { useWordSegForText, isWordSegReady, wordSegStarted } = await freshLoader()
    const hook = renderHook(({ text }) => useWordSegForText(text, 'Hallo Welt'), { initialProps: { text: 'Hello world' } })
    expect(wordSegStarted()).toBe(false)

    hook.rerender({ text: 'こんにちは' })
    await waitFor(() => expect(isWordSegReady()).toBe(true))
    expect(wasmRequests()).toBe(1)

    // Idempotent: more such text starts no second load.
    hook.rerender({ text: 'สวัสดี' })
    expect(isWordSegReady()).toBe(true)
  })
})

describe('a failed download', () => {
  it('leaves term states unknown, and is tried again after a while', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(new Response('', { status: 503 }))
    const { loadWordSeg, isWordSegReady, countWholeWords } = await freshLoader()
    const text = '新しいウィンドウを開く'

    expect(await loadWordSeg()).toBe(false)
    expect(isWordSegReady()).toBe(false)
    expect(countWholeWords(text, 'ウィンドウ')).toBeNull()
    // Soon after, a request does not download again.
    expect(await loadWordSeg()).toBe(false)
    expect(wasmRequests()).toBe(1)

    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000)
    expect(await loadWordSeg()).toBe(true)
    expect(wasmRequests()).toBe(2)
    expect(countWholeWords(text, 'ウィンドウ')).toBe(1)
  })
})

// A tab opened before a deploy asks for the module under its old hashed name,
// which the new server no longer has: a reload gets the new name.
describe('a module gone after a deploy', () => {
  it.each([
    ['a 404', () => new Response('Not found', { status: 404 })],
    ['a page that is not the module', () => new Response('<!doctype html><title>App</title>', { headers: { 'Content-Type': 'text/html' } })],
  ])('%s asks once for a reload and is never tried again', async (_, answer) => {
    vi.mocked(fetch).mockImplementation(async () => answer())
    const { useWordSegForLanguages, useWordSegForText, loadWordSeg, isWordSegReady, reloadForStaleChunk, wordSegStarted } = await freshLoader()

    // An editor in languages written with spaces needs no segmenter: no
    // download, so no message can follow.
    renderHook(() => useWordSegForLanguages('en', 'de'))
    expect(wordSegStarted()).toBe(false)

    renderHook(() => useWordSegForLanguages('en', 'ja'))
    await waitFor(() => expect(toast.warning).toHaveBeenCalledTimes(1))
    const [message, options] = toast.warning.mock.calls[0]
    expect(message).toBe('A newer version of the app is available. Reload the page to match terms in languages written without spaces.')
    expect(options.action.label).toBe('Reload')
    expect(options.action.onClick).toBe(reloadForStaleChunk)

    // Never downloaded again, not even after the retry delay, and said once.
    renderHook(() => useWordSegForText('新しいウィンドウ'))
    expect(await loadWordSeg()).toBe(false)
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000)
    expect(await loadWordSeg()).toBe(false)
    expect(wasmRequests()).toBe(1)
    expect(toast.warning).toHaveBeenCalledTimes(1)
    expect(isWordSegReady()).toBe(false)
    // Expected in every deploy window, like a stale chunk: no error notice.
    expect(notify).not.toHaveBeenCalled()
  })
})
