import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import {
  TRAIL_MAX_EVENTS, actionTrail, clearActionTrail, clickTarget, installActionTrail, recordTrail, trailApiPath, trailText, withTrailLine,
} from './action-trail'

const html = (markup: string) => {
  document.body.innerHTML = markup
  return document.body
}

beforeEach(() => clearActionTrail())

describe('recordTrail', () => {
  it('keeps the newest 50 events', () => {
    for (let i = 0; i < 70; i++) recordTrail({ kind: 'click', target: `Button ${i}` })
    const trail = actionTrail()
    expect(trail).toHaveLength(TRAIL_MAX_EVENTS)
    expect(trail[0]).toMatchObject({ target: 'Button 20' })
    expect(trail.at(-1)).toMatchObject({ target: 'Button 69' })
  })

  it('keeps no email address of a button', () => {
    recordTrail({ kind: 'click', target: 'Enable access anna@example.com' })
    expect(actionTrail()).toMatchObject([{ target: 'Enable access an email address' }])
  })

  it('caps a click target at 60 characters and a message at 200', () => {
    recordTrail({ kind: 'click', target: 'x'.repeat(100) })
    recordTrail({ kind: 'console', message: 'e'.repeat(500) })
    const [click, error] = actionTrail()
    expect(click.kind === 'click' && click.target.length).toBe(60)
    expect(error.kind === 'console' && error.message.length).toBe(200)
  })

  it.each([
    ['a dictionary word', '"Vertrag" added to the project dictionary', '"…" added to the project dictionary'],
    ['curly quotes and guillemets', 'Saved “geheim” and «secret»', 'Saved "…"'],
    ['a text with quotes inside', 'different target: "Er sagte "geheim" und ging"', 'different target: "…"'],
    ['a quote that never closes', 'different target: "Er sagte', 'different target: "…"'],
    ['a second quote that was cut off', 'Invalid content: "a", "der Vertrag mit', 'Invalid content: "…"'],
    ['an email address', 'Invite sent to anna@example.com', 'Invite sent to an email address'],
    ['a regular expression the server quotes', 'missing closing ): `(secret`', 'missing closing ): "…"'],
    ['a notice with an apostrophe', "Can't save: the file's task changed", "Can't save: the file's task changed"],
    ['code names in single quotes', "Cannot read properties of undefined (reading 'foo')", "Cannot read properties of undefined (reading 'foo')"],
  ])('keeps no quoted text of a notice or an error: %s', (_name, message, kept) => {
    recordTrail({ kind: 'toast', level: 'error', message })
    recordTrail({ kind: 'console', message })
    expect(actionTrail()).toMatchObject([{ message: kept }, { message: kept }])
  })

  it('cuts the quoted text before the length cap', () => {
    recordTrail({ kind: 'toast', level: 'error', message: `Inconsistent: "${'geheim '.repeat(60)}" in the file` })
    expect(actionTrail()).toMatchObject([{ message: 'Inconsistent: "…" in the file' }])
  })

  it('keeps a notice under the line it was given, and shows it as it is', () => {
    const text = 'Fix QA error before confirming: Placeable(s) missing from target: ACME-77'
    expect(withTrailLine(text, 'Fix QA errors before confirming')).toBe(text)
    recordTrail({ kind: 'toast', level: 'error', message: text })
    expect(actionTrail()).toMatchObject([{ message: 'Fix QA errors before confirming' }])
  })

  // The support team's pages show other organizations' reports.
  it('records nothing on the support team’s pages', () => {
    window.history.replaceState({}, '', '/Platform/issues/12')
    try {
      recordTrail({ kind: 'click', target: 'Resolve' })
      recordTrail({ kind: 'page', path: '/Platform/issues/12' })
    } finally {
      window.history.replaceState({}, '', '/')
    }
    expect(actionTrail()).toEqual([])
  })
})

describe('clickTarget', () => {
  it('names a control by its label, else the nearest data-guide id', () => {
    html('<button id="a" aria-label="Close panel">×</button><div data-guide="editor.toolbar"><button id="b"><svg id="icon"></svg></button></div><a id="c" href="/x">Projects</a>')
    expect(clickTarget(document.getElementById('a'))).toBe('Close panel')
    expect(clickTarget(document.getElementById('icon'))).toBe('editor.toolbar')
    expect(clickTarget(document.getElementById('c'))).toBe('Projects')
  })

  it('records no typed text: not a text field, not a list option, nothing marked private', () => {
    html('<input id="t" type="text" value="secret" /><textarea id="ta">secret</textarea>'
      + '<div role="option" id="o">Add tag "secret"</div><div data-private><button id="p">secret</button></div>')
    expect(clickTarget(document.getElementById('t'))).toBeUndefined()
    expect(clickTarget(document.getElementById('ta'))).toBeUndefined()
    expect(clickTarget(document.getElementById('o'))).toBe('a list option')
    expect(clickTarget(document.getElementById('p'))).toBeUndefined()
  })

  it('names a control that holds customer text by its neutral label', () => {
    html('<button id="m" data-private="a translation match" aria-label="Insert secret"><span id="text">secret</span></button>')
    expect(clickTarget(document.getElementById('text'))).toBe('a translation match')
  })
})

describe('trailApiPath', () => {
  it('keeps the path of a same-origin API call, without the query or a token', () => {
    expect(trailApiPath('/api/tms/3/entries?q=hello world')).toBe('/api/tms/3/entries')
    expect(trailApiPath('/api/chat/uploads/3f1c9a2e-0b4d-4c7e-9a51-6d2f8e7b1c04')).toBe('/api/chat/uploads/:token')
    expect(trailApiPath('/api/shared/charts/Zx81kQp0aLm3nB7vT2cR9w')).toBe('/api/shared/charts/:token')
    expect(trailApiPath('/api/auth/notification-preferences')).toBe('/api/auth/notification-preferences')
    expect(trailApiPath('https://api.anthropic.com/v1/messages')).toBeUndefined()
    expect(trailApiPath('/assets/app.js')).toBeUndefined()
  })
})

describe('installActionTrail', () => {
  const realFetch = window.fetch
  const realError = console.error
  let stop: () => void
  afterEach(() => {
    stop?.()
    window.fetch = realFetch
    console.error = realError
  })

  it('records failed API calls, console errors and clicks, then lets go', async () => {
    window.fetch = vi.fn(async (input: RequestInfo | URL) =>
      new Response('{}', { status: String(input).includes('fail') ? 500 : 200 })) as typeof fetch
    console.error = vi.fn()
    stop = installActionTrail()
    html('<button id="save">Save</button>')

    await fetch('/api/projects/1')
    await fetch('/api/projects/fail?x=1', { method: 'post' })
    console.error(new Error('boom'), 'at render')
    document.getElementById('save')!.click()
    expect(actionTrail().map(trailText)).toEqual([
      'POST /api/projects/fail failed (500)',
      'Console error: boom at render',
      'Clicked “Save”',
    ])

    stop()
    await fetch('/api/projects/fail')
    expect(actionTrail()).toHaveLength(3)
  })

  it('shares one recorder between nested installs', async () => {
    window.fetch = vi.fn(async () => new Response('', { status: 404 })) as typeof fetch
    const first = installActionTrail()
    const second = installActionTrail()
    await fetch('/api/x')
    expect(actionTrail()).toHaveLength(1)
    second()
    await fetch('/api/x')
    expect(actionTrail()).toHaveLength(2)
    first()
    stop = () => {}
  })
})
