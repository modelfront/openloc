// postForm is the one multipart upload every form upload goes through (files,
// translation memories, term bases, Update from file, MadCap Flare projects).
// Each caller's component tests mock it away, so how it reads the server's
// answer is pinned here: the body on success, the server's message on an
// error, a sign-out on 401, and the upload progress.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

const mockLogout = vi.fn()
vi.mock('./request', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./request')>()),
  getToken: () => 'tok',
  logout: (...a: unknown[]) => mockLogout(...a),
}))

import { ApiError } from './request'
import { postForm, UPLOAD_CANCELLED } from './post-form'

type Outcome = { status: number; body?: string } | 'error' | 'hang'

class FakeXHR {
  static next: Outcome = { status: 200, body: '{}' }
  static last: FakeXHR
  status = 0
  statusText = ''
  responseText = ''
  withCredentials = false
  headers: Record<string, string> = {}
  url = ''
  upload: { onprogress: ((e: { lengthComputable: boolean; loaded: number; total: number }) => void) | null } = { onprogress: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null
  constructor() { FakeXHR.last = this }
  open(_method: string, url: string) { this.url = url }
  setRequestHeader(k: string, v: string) { this.headers[k] = v }
  abort() { this.onabort?.() }
  send() {
    this.upload.onprogress?.({ lengthComputable: true, loaded: 1, total: 4 })
    const o = FakeXHR.next
    if (o === 'hang') return
    if (o === 'error') { this.onerror?.(); return }
    this.status = o.status
    this.responseText = o.body ?? ''
    this.onload?.()
  }
}

const send = <T = unknown>(onProgress?: (pct: number) => void) =>
  postForm<T>('/projects/7/flare-packages', new FormData(), onProgress)

beforeEach(() => {
  mockLogout.mockReset()
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
})
afterEach(() => vi.unstubAllGlobals())

describe('postForm', () => {
  it('posts with the token, reports progress and resolves the body', async () => {
    FakeXHR.next = { status: 201, body: JSON.stringify({ data: { id: 5 } }) }
    const progress = vi.fn()
    await expect(send(progress).promise).resolves.toEqual({ data: { id: 5 } })
    expect(FakeXHR.last.url).toBe('/api/projects/7/flare-packages')
    expect(FakeXHR.last.headers['Authorization']).toBe('Bearer tok')
    expect(FakeXHR.last.withCredentials).toBe(true)
    expect(progress).toHaveBeenCalledWith(25)
  })

  it("rejects with the server's message, status and body", async () => {
    const body = { error: { message: 'The zip is larger than 500 MB.' } }
    FakeXHR.next = { status: 413, body: JSON.stringify(body) }
    const err = await send().promise.catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 413, message: 'The zip is larger than 500 MB.', body })
  })

  it('takes an error given as a plain string', async () => {
    FakeXHR.next = { status: 409, body: JSON.stringify({ error: 'Already imported.' }) }
    await expect(send().promise).rejects.toMatchObject({ status: 409, message: 'Already imported.' })
  })

  it('signs out on 401', async () => {
    FakeXHR.next = { status: 401, body: '{}' }
    await expect(send().promise).rejects.toMatchObject({ status: 401 })
    expect(mockLogout).toHaveBeenCalledWith({ returnHere: true })
  })

  it('rejects a body that is not JSON', async () => {
    FakeXHR.next = { status: 502, body: '<html>Bad gateway</html>' }
    await expect(send().promise).rejects.toMatchObject({ status: 502, message: 'Invalid response from server' })
  })

  it('tells a network failure from a cancel', async () => {
    FakeXHR.next = 'error'
    await expect(send().promise).rejects.toMatchObject({ status: 0, message: 'Upload failed' })

    FakeXHR.next = 'hang'
    const post = send()
    post.abort()
    await expect(post.promise).rejects.toMatchObject({ status: 0, message: UPLOAD_CANCELLED })
    expect(mockLogout).not.toHaveBeenCalled()
  })
})
