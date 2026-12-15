// Update from file only works if these query parameters and form fields
// match what POST /api/files/{fileID}/reimport reads
// (internal/file/handler_reimport.go); the component tests mock reimportFile,
// so the request is pinned here. The reviewer's name is personal data, so it
// travels in the body, never in the URL that access logs keep.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

vi.mock('./request', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./request')>()),
  getToken: () => null,
}))

import { reimportFile } from './files'

class FakeXHR {
  static urls: string[] = []
  static bodies: FormData[] = []
  status = 200
  statusText = 'OK'
  responseText = JSON.stringify({ data: { applied: true } })
  withCredentials = false
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null
  open(_method: string, url: string) { FakeXHR.urls.push(url) }
  setRequestHeader() {}
  send(body: FormData) { FakeXHR.bodies.push(body); this.onload?.() }
}

const query = () => Object.fromEntries(new URLSearchParams(FakeXHR.urls[0].split('?')[1]))
const file = new File(['<xliff/>'], 'demo_de.xlf')

beforeEach(() => {
  FakeXHR.urls = []
  FakeXHR.bodies = []
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
})
afterEach(() => vi.unstubAllGlobals())

describe('reimportFile', () => {
  it('sends only the language when nothing is forced or kept', async () => {
    await reimportFile(42, file, { lang: 'de' })
    expect(FakeXHR.urls[0].startsWith('/api/files/42/reimport?')).toBe(true)
    expect(query()).toEqual({ lang: 'de' })
  })

  it('sends force and keep_locks under the names the API reads', async () => {
    await reimportFile(42, file, { lang: 'de', force: true, keepLocks: true })
    expect(query()).toEqual({ lang: 'de', force: 'true', keep_locks: 'true' })
  })

  it('sends the review options under the names the API reads', async () => {
    await reimportFile(42, file, { lang: 'de', dryRun: true, confirmChanged: true, reviewer: '  Anna ' })
    expect(query()).toEqual({ lang: 'de', dry_run: 'true', confirm_changed: 'true' })
    expect(FakeXHR.bodies[0].get('reviewer')).toBe('Anna')
  })

  it('sends the preview snapshot in the body', async () => {
    await reimportFile(42, file, { lang: 'de', force: true, ifSnapshot: 'abc123' })
    expect(query()).toEqual({ lang: 'de', force: 'true' })
    expect(FakeXHR.bodies[0].get('if_snapshot')).toBe('abc123')
    expect(FakeXHR.bodies[0].get('file')).toBeInstanceOf(File)
  })

  it('leaves out an empty reviewer name', async () => {
    await reimportFile(42, file, { lang: 'de', reviewer: '   ' })
    expect(query()).toEqual({ lang: 'de' })
    expect(FakeXHR.bodies[0].has('reviewer')).toBe(false)
  })
})
