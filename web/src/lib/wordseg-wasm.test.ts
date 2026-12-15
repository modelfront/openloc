// @vitest-environment node
import { join } from 'node:path'
import { build, type Rollup } from 'vite'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

// Vite rewrites every chunk that names an asset file and, with source maps on,
// maps that chunk a second time. word-boundary.ts is in the app's main chunk
// (about 3 MB), where that pass costs the image build about 400 MB of heap,
// enough to run it out of memory. So the WASM file's URL lives in a chunk of
// its own, loaded on first use.
it('keeps the WASM file URL out of the chunk that imports the segmenter', async () => {
  const out = (await build({
    configFile: false,
    root: join(__dirname, '../..'),
    logLevel: 'silent',
    resolve: { alias: { '@': join(__dirname, '..') } },
    build: {
      write: false,
      rollupOptions: {
        input: join(__dirname, 'word-boundary.ts'),
        preserveEntrySignatures: 'strict',
        // Packages stay out: only this app's modules decide the chunks.
        external: id => /^[\w@]/.test(id) && !id.startsWith('@/'),
      },
    },
  })) as Rollup.RollupOutput

  const wasm = out.output.find(o => o.type === 'asset' && o.fileName.endsWith('.wasm'))
  expect(wasm?.fileName).toMatch(/^assets\/wordseg-.+\.wasm$/)
  const chunks = out.output.filter(o => o.type === 'chunk')
  const entry = chunks.find(c => c.isEntry)
  expect(entry?.facadeModuleId).toBe(join(__dirname, 'word-boundary.ts'))
  expect(entry?.code).not.toContain(wasm!.fileName)
  const naming = chunks.filter(c => c.code.includes(wasm!.fileName))
  expect(naming).toHaveLength(1)
  expect(naming[0].code.length).toBeLessThan(200)
}, 30_000)

// The load's first step fetches the small chunk that names the WASM file.
describe('when the chunk that names the file does not load', () => {
  const WASM_URL = '../../../internal/wordseg/wordseg.wasm?url'
  const warning = vi.fn()
  const notify = vi.fn()
  const fetch = vi.fn()
  // Whether lib/lazy-reload.ts takes the import's error for a missing chunk
  // (its own tests pin the browsers' messages; vitest wraps an error thrown
  // by a mock factory, so the message cannot come through here).
  const isChunkLoadError = vi.fn()

  beforeEach(() => {
    vi.resetModules()
    vi.doMock('sonner', () => ({ toast: { warning } }))
    vi.doMock('./errtrack', () => ({ notify }))
    vi.doMock('./lazy-reload', async importOriginal => ({ ...(await importOriginal<object>()), isChunkLoadError }))
    vi.doMock(WASM_URL, () => {
      throw new TypeError('Failed to fetch dynamically imported module: https://app.example.com/assets/wordseg-0ld.js')
    })
    vi.stubGlobal('fetch', fetch)
  })

  afterEach(() => {
    vi.doUnmock(WASM_URL)
    vi.unstubAllGlobals()
    vi.resetAllMocks()
  })

  it('asks for a reload when a deploy replaced it, as for the file itself', async () => {
    isChunkLoadError.mockReturnValue(true)
    const { loadWordSeg, isWordSegReady } = await import('./wordseg-wasm')

    await expect(loadWordSeg()).resolves.toBe(false)
    expect(warning).toHaveBeenCalledWith(
      expect.stringContaining('Reload the page'),
      expect.objectContaining({ id: 'wordseg-stale', action: expect.objectContaining({ label: 'Reload' }) }),
    )
    expect(notify).not.toHaveBeenCalled()
    expect(fetch).not.toHaveBeenCalled()
    expect(isWordSegReady()).toBe(false)
  })

  it('reports any other failure, with no reload toast', async () => {
    isChunkLoadError.mockReturnValue(false)
    const { loadWordSeg } = await import('./wordseg-wasm')

    await expect(loadWordSeg()).resolves.toBe(false)
    expect(warning).not.toHaveBeenCalled()
    expect(fetch).not.toHaveBeenCalled()
    expect(notify).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ name: 'WordSegError', context: { stage: 'load' } }))
  })
})
