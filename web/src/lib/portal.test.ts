import { describe, it, expect, onTestFinished } from 'vitest'
import { ApiError, type PortalSetup } from '@/api'
import {
  fileDone,
  requestTotalWords,
  portalErrorText, portalMayEdit, portalStatusChip, preselectSetupId, sameLanguages, setupLanguageCodes, setupLanguageCount,
} from './portal'
import { setPortalHost } from './portal-host'

const org = (id: number, is_default = false): PortalSetup => ({ id, name: `Org ${id}`, is_default, kind: 'ai', automated: true, text: true, engines: [], source_language: '', target_languages: [] })

describe('portalStatusChip', () => {
  it('names running and done as the Projects list does: In progress, Completed', () => {
    expect(portalStatusChip('draft')).toEqual({ color: 'grey', label: 'Draft' })
    expect(portalStatusChip('running')).toEqual({ color: 'blue', label: 'In progress' })
    expect(portalStatusChip('done')).toEqual({ color: 'green', label: 'Completed' })
    expect(portalStatusChip('editing')).toEqual({ color: 'yellow', label: 'Editing' })
    expect(portalStatusChip('failed')).toEqual({ color: 'red', label: 'Failed' })
  })

  it('shows an unknown status as a grey chip, never the raw value', () => {
    expect(portalStatusChip('queued')).toEqual({ color: 'grey', label: 'Unknown' })
  })
})

describe('preselectSetupId', () => {
  const setups = [org(1), org(2, true), org(3)]

  it('keeps the last choice while it is still offered', () => {
    expect(preselectSetupId(setups, 3)).toBe(3)
  })

  it('falls back to the org default when the last choice is gone or absent', () => {
    expect(preselectSetupId(setups, 99)).toBe(2)
    expect(preselectSetupId(setups, null)).toBe(2)
  })

  it('takes the first setup when none is the default, and null when there are none', () => {
    expect(preselectSetupId([org(5), org(6)], undefined)).toBe(5)
    expect(preselectSetupId([], 1)).toBeNull()
  })
})

describe('setupLanguageCount', () => {
  it('counts the template targets, and says any language with none', () => {
    expect(setupLanguageCount({ target_languages: ['de', 'fr'] })).toBe(2)
    expect(setupLanguageCount({ target_languages: [] })).toBeNull()
  })
})

describe('sameLanguages', () => {
  it('ignores order but not a missing or extra language', () => {
    expect(sameLanguages(['de', 'fr'], ['fr', 'de'])).toBe(true)
    expect(sameLanguages(['de'], ['de', 'fr'])).toBe(false)
    expect(sameLanguages(['de', 'it'], ['de', 'fr'])).toBe(false)
  })
})

describe('portalErrorText', () => {
  const apiError = (status: number, code: string) =>
    new ApiError(status, 'server words', { error: { code, message: 'server words' } })

  it('gives the known codes a friendly sentence', () => {
    expect(portalErrorText(apiError(409, 'portal_not_set_up'), 'x')).toBe('The translation portal is not set up yet. Ask your admin.')
    expect(portalErrorText(apiError(429, 'rate_limited'), 'x')).toBe('Too many requests at once. Wait a moment and try again.')
  })

  it("keeps the server's message for other codes, and the fallback when there is none", () => {
    expect(portalErrorText(apiError(400, 'bad_request'), 'x')).toBe('server words')
    expect(portalErrorText('boom', 'Could not start')).toBe('Could not start')
  })
})


describe('setup languages', () => {
  const all = ['en', 'de', 'fr']

  it("offers a template's own languages, and every language where it has none", () => {
    expect(setupLanguageCodes({ source_language: 'en', target_languages: ['de'] }, all)).toEqual({ sources: ['en'], targets: ['de'] })
    expect(setupLanguageCodes({ source_language: '', target_languages: [] }, all)).toEqual({ sources: all, targets: all })
    expect(setupLanguageCodes({ source_language: 'en', target_languages: [] }, all)).toEqual({ sources: ['en'], targets: all })
    expect(setupLanguageCodes(undefined, all)).toEqual({ sources: all, targets: all })
  })
})

describe('portalMayEdit', () => {
  it('lets customers and managers open the editor, not linguists', () => {
    expect(portalMayEdit('customer')).toBe(true)
    expect(portalMayEdit('project_manager')).toBe(true)
    expect(portalMayEdit('owner')).toBe(true)
    expect(portalMayEdit('linguist')).toBe(false)
    expect(portalMayEdit(undefined)).toBe(false)
  })

  it('lets a customer alone on the Portal’s own host', () => {
    setPortalHost(true)
    onTestFinished(() => setPortalHost(false))
    expect(portalMayEdit('customer')).toBe(true)
    expect(portalMayEdit('project_manager')).toBe(false)
    expect(portalMayEdit('owner')).toBe(false)
  })
})

describe('request summary helpers', () => {
  const file = (name: string, words: number, statuses: string[]) => ({
    id: 1, name, word_count: words, tm_words: 0, tm_percent: 0,
    languages: statuses.map((status, i) => ({ language: `l${i}`, status: status as 'done', job_id: i })),
  })

  it('counts each file once per target language', () => {
    expect(requestTotalWords({ files: [file('a.docx', 145, ['done', 'done'])] })).toBe(290)
    expect(requestTotalWords({ files: [file('a.docx', 10, ['done']), file('b.docx', 5, ['done', 'running', 'failed'])] })).toBe(25)
  })

  it('calls a file done only when every language is', () => {
    expect(fileDone(file('a', 1, ['done', 'done']))).toBe(true)
    expect(fileDone(file('a', 1, ['done', 'running']))).toBe(false)
    expect(fileDone(file('a', 1, ['done', 'editing']))).toBe(false)
    expect(fileDone(file('a', 1, []))).toBe(false)
  })
})
