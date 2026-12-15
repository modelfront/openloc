// wordseg-wasm — loads internal/wordseg/wordseg.wasm (ICU4X's dictionary word
// segmenter, the file the Go server runs too) and calls it. lib/word-boundary.ts
// is the API the app uses; this file only knows the module.
//
// The file is about 4.5 MB (under 3 MB compressed), so it is fetched and
// compiled asynchronously; once loaded, every call is synchronous. When a
// deploy has replaced the file, the user is asked to reload the page.

import { toast } from 'sonner'
import { notify } from './errtrack'
import { isChunkLoadError, reloadForStaleChunk } from './lazy-reload'

// ─── The WASM module ──────────────────────────────────────────────────────

interface WordSegExports {
  memory: WebAssembly.Memory
  wordseg_alloc(size: number): number
  wordseg_free(ptr: number, size: number): void
  wordseg_utf16(text: number, len: number, out: number): number
}

const MIN_BUFFER = 64 << 10

/** One instance of the module and its reusable input/output buffer. */
class Segmenter {
  private readonly x: WordSegExports
  private buf = 0
  private cap = 0

  constructor(exports: WordSegExports) {
    this.x = exports
  }

  /** Calls `mark` with each boundary of `text`, as UTF-16 offsets. */
  boundaries(text: string, mark: (offset: number) => void): void {
    const n = text.length
    const outOff = (n * 2 + 7) & ~7
    const need = outOff + (n + 1) * 4
    if (need > this.cap) {
      if (this.buf) this.x.wordseg_free(this.buf, this.cap)
      this.buf = 0
      const size = Math.max(need, 2 * this.cap, MIN_BUFFER)
      const ptr = this.x.wordseg_alloc(size)
      if (!ptr) throw new Error(`wordseg_alloc: no memory for ${size} bytes`)
      this.buf = ptr
      this.cap = size
    }
    // Views are made after each call into the module: memory may grow and
    // detach the old buffer.
    const units = new Uint16Array(this.x.memory.buffer, this.buf, n)
    for (let i = 0; i < n; i++) units[i] = text.charCodeAt(i)
    const count = this.x.wordseg_utf16(this.buf, n, this.buf + outOff)
    if (count > n + 1) throw new Error(`wordseg_utf16: ${count} boundaries for ${n} code units`)
    const out = new Uint32Array(this.x.memory.buffer, this.buf + outOff, count)
    for (let i = 0; i < count; i++) mark(out[i])
  }
}

/** The most UTF-16 code units one call to the module segments. */
export const CHUNK_UNITS = 8192

// A whitespace character (JavaScript's \s) or "。" is a boundary anyway and
// ends every dictionary run, so a cut right after one changes no boundary.
const CUT_AFTER = /[\s。]/

/**
 * Where the chunk of `text` that starts at `from` ends: the whole rest when it
 * fits in CHUNK_UNITS, else right after the last whitespace character or "。"
 * in the window, else at the limit, one unit earlier when the limit would
 * split a surrogate pair. Go cuts the same way (internal/wordseg chunkEnd);
 * the shared fixture (boundaries.json, groups chunk and long) pins the cut.
 */
export function chunkEnd(text: string, from: number): number {
  const limit = from + CHUNK_UNITS
  if (text.length <= limit) return text.length
  for (let i = limit - 1; i >= from; i--) {
    if (CUT_AFTER.test(text[i])) return i + 1
  }
  const high = text.charCodeAt(limit - 1)
  const low = text.charCodeAt(limit)
  return high >= 0xd800 && high <= 0xdbff && low >= 0xdc00 && low <= 0xdfff ? limit - 1 : limit
}

function segmentBoundaries(seg: Segmenter, text: string): Uint8Array {
  const marks = new Uint8Array(text.length + 1)
  for (let start = 0; start < text.length; ) {
    const end = chunkEnd(text, start)
    seg.boundaries(text.slice(start, end), b => { marks[start + b] = 1 })
    start = end
  }
  marks[0] = 1
  marks[text.length] = 1
  return marks
}

// ─── Loading ──────────────────────────────────────────────────────────────

type LoadState = 'idle' | 'loading' | 'ready' | 'failed' | 'stale'

/** A failed download or compile is tried again on the next request after this. */
const RETRY_AFTER_MS = 30_000

let state: LoadState = 'idle'
let segmenter: Segmenter | null = null
let loading: Promise<boolean> = Promise.resolve(false)
let attempt = 0
let failedAt = 0
const listeners = new Set<() => void>()

function emit() {
  for (const fn of [...listeners]) fn()
}

function failed(err: unknown, stage: 'load' | 'segment') {
  segmenter = null
  state = 'failed'
  failedAt = Date.now()
  notify(err, { name: 'WordSegError', context: { stage } })
  // A segment failure happens while a component renders: tell the
  // subscribers after it, not during it.
  queueMicrotask(emit)
}

// The file's name is content-hashed, so a page opened before a deploy asks
// for a file the server no longer has: a 404, or a page that is not the
// module. The small chunk that holds the name is hashed too. Only a reload
// gets the new names.
class StaleModuleError extends Error {}

const WASM_MAGIC = [0x00, 0x61, 0x73, 0x6d] // "\0asm"

// Never fetched again, and the user is asked once. No error notice: it is
// expected in every deploy window, like a stale chunk (lib/lazy-reload.ts).
// No silent reload: the open editor may hold an edit not saved yet.
function stale() {
  segmenter = null
  state = 'stale'
  toast.warning('A newer version of the app is available. Reload the page to match terms in languages written without spaces.', {
    id: 'wordseg-stale',
    duration: Infinity,
    action: { label: 'Reload', onClick: reloadForStaleChunk },
  })
  emit()
}

async function fetchModule(): Promise<WebAssembly.Module> {
  // Imported here, not at the top: the URL then lives in a small chunk of its
  // own. Vite rewrites and maps again every chunk that names an asset file,
  // which costs the build hundreds of MB of heap on the app's main chunk
  // (lib/wordseg-wasm.test.ts).
  const wasmUrl = await import('../../../internal/wordseg/wordseg.wasm?url').then(m => m.default, (err: unknown) => {
    throw isChunkLoadError(err) ? new StaleModuleError(String(err)) : err
  })
  const res = await fetch(wasmUrl)
  if (res.status === 404) throw new StaleModuleError('wordseg.wasm: HTTP 404')
  if (!res.ok) throw new Error(`wordseg.wasm: HTTP ${res.status}`)
  const type = res.headers.get('Content-Type')?.split(';')[0].trim()
  if (type === 'application/wasm' && typeof WebAssembly.compileStreaming === 'function') {
    return WebAssembly.compileStreaming(res)
  }
  // A server that does not send application/wasm: check and compile the bytes.
  const bytes = new Uint8Array(await res.arrayBuffer())
  if (!WASM_MAGIC.every((b, i) => bytes[i] === b)) throw new StaleModuleError('wordseg.wasm: not a WebAssembly module')
  return WebAssembly.compile(bytes)
}

function start(compile: () => Promise<WebAssembly.Module>): Promise<boolean> {
  const mine = ++attempt
  state = 'loading'
  loading = compile()
    .then(module => WebAssembly.instantiate(module, {}))
    .then(instance => {
      if (state !== 'ready') {
        segmenter = new Segmenter(instance.exports as unknown as WordSegExports)
        state = 'ready'
        emit()
      }
      return true
    }, err => {
      // A newer attempt (the vitest helper's bytes) decides instead.
      if (mine === attempt && state !== 'ready') {
        if (err instanceof StaleModuleError) stale()
        else failed(err, 'load')
      }
      return state === 'ready'
    })
  return loading
}

/**
 * Loads the word segmenter, once: later calls share the first one's promise.
 * Resolves true once it is ready, false when loading failed (tried again on a
 * request after RETRY_AFTER_MS; never when a deploy replaced the file).
 * `bytes` compiles the given file instead of fetching it (vitest reads it from
 * disk) and supersedes a download in flight.
 */
export function loadWordSeg(bytes?: BufferSource): Promise<boolean> {
  if (state === 'ready') return Promise.resolve(true)
  if (bytes) return start(() => WebAssembly.compile(bytes))
  if (state === 'loading') return loading
  if (state === 'stale') return Promise.resolve(false)
  if (state === 'failed' && Date.now() - failedAt < RETRY_AFTER_MS) return Promise.resolve(false)
  return start(fetchModule)
}

/**
 * The segmenter's boundaries over `text` (UTF-16 offsets marked 1, both ends
 * included); null while it is not loaded. A failure inside the module is
 * reported, drops the module (loaded again on a later request) and answers
 * null.
 */
export function wordSegBoundaries(text: string): Uint8Array | null {
  if (!segmenter) return null
  try {
    return segmentBoundaries(segmenter, text)
  } catch (err) {
    failed(err, 'segment')
    return null
  }
}

/** Whether the segmenter is loaded or loading. */
export function wordSegStarted(): boolean {
  return state === 'ready' || state === 'loading'
}

export function isWordSegReady(): boolean {
  return state === 'ready'
}

/** Calls `onChange` when the segmenter becomes ready (or fails); returns the
 *  unsubscribe function. */
export function subscribeWordSeg(onChange: () => void): () => void {
  listeners.add(onChange)
  return () => { listeners.delete(onChange) }
}
