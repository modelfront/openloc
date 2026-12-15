import { describe, it, expect, vi, beforeAll } from 'vitest'
import Honeybadger from '@honeybadger-io/js'
import { initErrtrack, isForeignNotice, resetThrottle } from './errtrack'

vi.mock('@honeybadger-io/js', () => ({
  default: { configure: vi.fn(), beforeNotify: vi.fn(), notify: vi.fn() },
}))

const ORIGIN = 'https://eu.app.example.com'
const frame = (file: string) => ({ file, method: 'f', number: 1, column: 1 })

describe('isForeignNotice', () => {
  it.each([
    // A browser's own injected script (a wallet in Brave) runs as page code:
    // its only frame is the page address.
    ['an injected script on the page', [frame(`${ORIGIN}/issues/401`)], true],
    ['a browser extension file', [frame('safari-web-extension://ABC/content.js')], true],
    ['a chrome extension file', [frame('chrome-extension://abc/inject.js')], true],
    ['a script from another site', [frame('https://cdn.example.net/widget.js')], true],
    ['our built bundle', [frame(`${ORIGIN}/assets/index-D0dIGBlf.js`)], false],
    ['our bundle under an extension frame', [frame('chrome-extension://abc/inject.js'), frame(`${ORIGIN}/assets/index-D0dIGBlf.js`)], false],
    ['our dev server source', [frame(`${ORIGIN}/src/lib/request.ts?t=1`)], false],
    ['no frames', [], false],
    ['frames without a file address', [frame(''), frame('[native code]')], false],
  ])('%s → %s', (_label, backtrace, want) => {
    expect(isForeignNotice({ backtrace }, ORIGIN)).toBe(want)
  })

  it('keeps a notice with no backtrace', () => {
    expect(isForeignNotice({}, ORIGIN)).toBe(false)
  })
})

describe('the registered notice hooks', () => {
  beforeAll(async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response(JSON.stringify({ error_reporting: true }))))
    await initErrtrack()
    vi.unstubAllGlobals()
  })

  // The SDK drops a notice when any beforeNotify hook returns false.
  const sent = (notice: object) => {
    resetThrottle()
    return vi.mocked(Honeybadger.beforeNotify).mock.calls.every(([hook]) => hook?.(notice as never) !== false)
  }

  it('drop an error thrown only by code that is not ours', () => {
    const origin = window.location.origin
    expect(sent({ name: 'TypeError', message: 'x', backtrace: [frame(`${origin}/issues/401`)] })).toBe(false)
  })

  it('send an error thrown by our code', () => {
    const origin = window.location.origin
    expect(sent({ name: 'TypeError', message: 'x', backtrace: [frame(`${origin}/assets/index-D0dIGBlf.js`)] })).toBe(true)
  })
})
