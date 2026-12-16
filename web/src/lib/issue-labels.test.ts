import { describe, it, expect } from 'vitest'
import { optionSearchText } from '@/components/ui/combobox'
import { ISSUE_AREA_OPTIONS, issueDefaultsFromToolArgs } from './issue-labels'

describe('issueDefaultsFromToolArgs', () => {
  const args = {
    kind: 'bug', severity: 'major', areas: ['editor'], title: 'Editor stops at 100', description: 'It does.',
    verification: 'verified', verification_note: 'The job has 120 segments.',
  }

  it("keeps the assistant's check with the token that proves it", () => {
    expect(issueDefaultsFromToolArgs(args, 'tok').verification)
      .toEqual({ result: 'verified', note: 'The job has 120 segments.', token: 'tok' })
  })

  it('drops a check without a token, a note or a known result', () => {
    expect(issueDefaultsFromToolArgs(args).verification).toBeUndefined()
    expect(issueDefaultsFromToolArgs({ ...args, verification_note: undefined }, 'tok').verification).toBeUndefined()
    expect(issueDefaultsFromToolArgs({ ...args, verification: 'probably' }, 'tok').verification).toBeUndefined()
  })

  it('falls back to the form defaults for values it does not know', () => {
    expect(issueDefaultsFromToolArgs({ kind: 'praise', priority: 'urgent', areas: 'kitchen' }))
      .toMatchObject({ kind: undefined, priority: undefined, areas: undefined })
    expect(issueDefaultsFromToolArgs({ priority: 'high' }).priority).toBe('high')
  })

  it.each(['question', 'feedback'])('knows a %s, which takes none of the assistant’s screenshots', kind => {
    const plain = issueDefaultsFromToolArgs({ ...args, kind, attachment_upload_ids: ['abc'] })
    expect(plain).toMatchObject({ kind, areas: ['editor'], title: 'Editor stops at 100', description: 'It does.' })
    expect(plain.screenshotUploadIds).toEqual([])
    // The same arguments as a bug keep them.
    expect(issueDefaultsFromToolArgs({ ...args, attachment_upload_ids: ['abc'] }).screenshotUploadIds).toEqual(['abc'])
  })

  it('keeps the known areas and drops the rest', () => {
    expect(issueDefaultsFromToolArgs({ areas: ['qa', 'kitchen', 'ai_engines', 'portals'] }).areas).toEqual(['qa', 'portals'])
  })
})

describe('area search words', () => {
  const find = (q: string) => ISSUE_AREA_OPTIONS.filter(o => optionSearchText(o).includes(q)).map(o => o.value)

  it('finds an area by the names of the areas it covers', () => {
    expect(find('ai engines')).toEqual(['mt'])
    expect(find('prompt')).toEqual(['mt'])
    expect(find('project settings')).toEqual(['projects'])
  })
})
