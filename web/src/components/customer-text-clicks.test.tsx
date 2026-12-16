// Controls whose label is customer text: a click on one is recorded under a
// neutral label, never with the text.
import { describe, it, expect } from 'vitest'
import type { ReactElement } from 'react'
import { render, screen } from '@testing-library/react'
import { DataTable } from '@/components/ui/data-table'
import { MultiCombobox } from '@/components/ui/combobox'
import { CONFLICT_COLUMNS } from '@/components/tm/tm-conflict-columns'
import { LLMCallRow } from '@/components/debug/LLMCallRow'
import { clickTarget } from '@/lib/action-trail'
import type { LLMDebugEntry } from '@/api'
import type { TMImportConflict } from '@/api/tm-conflicts'
import { MatchCardButton } from './EditorSidebarTMMatchCard'
import MissingTagsBar from './MissingTagsBar'
import SpellFixFields from './SpellFixFields'

const conflict = {
  id: 1, source_text: 'geheim', source_language: 'en', target_language: 'de', existing: null,
  incoming: { text: 'geheim', date: '', by: '' }, file_name: '',
} as unknown as TMImportConflict

const call = {
  time: '2026-01-01T00:00:00Z', kind: 'translate', provider: 'p', status: 500, duration_ms: 1, error: 'geheim',
  request_body: '', response_body: '',
} as unknown as LLMDebugEntry

const CASES: [string, ReactElement, () => Element, string][] = [
  ['a translation match', <MatchCardButton percent={90} stale={false}>geheim</MatchCardButton>,
    () => screen.getByText('geheim'), 'a translation match'],
  ['a missing tag', <MissingTagsBar missing={[{ tagType: 'ph', tagId: '1', ctype: '', rawXml: '<ph id="1">geheim</ph>' }]} onInsert={() => {}} onInsertAll={() => {}} />,
    () => screen.getByTestId('missing-tag-chip'), 'a missing tag'],
  ['a spelling suggestion', <SpellFixFields targetText="geheim" offset={0} length={6} message="" suggestions={['geheime']} replacement="" onReplacementChange={() => {}} />,
    () => screen.getByRole('radio', { name: 'geheime' }), 'a spelling suggestion'],
  ['the × of a picked value', <MultiCombobox value={['g']} onChange={() => {}} options={[{ value: 'g', label: 'geheim' }]} />,
    () => screen.getByRole('button', { name: 'Remove geheim' }), 'Remove a picked value'],
  ['a TM import conflict', <DataTable data={[conflict]} columns={CONFLICT_COLUMNS} meta={{ decide: () => {}, busy: false }} />,
    () => screen.getByTestId('tm-conflict-decide'), 'Decide'],
  ['an AI call', <LLMCallRow entry={call} />, () => screen.getByText('geheim'), 'an AI call'],
]

describe('a click on customer text', () => {
  it.each(CASES)('%s', (_name, ui, control, label) => {
    render(ui)
    expect(clickTarget(control())).toBe(label)
  })
})
