import { describe, it, expect } from 'vitest'
import {
  defaultStepScope,
  parseStepScope,
  stepScopeForType,
  stepScopeHints,
  stepScopeSummary,
  stepScopeToWire,
  toggleStepScope,
  type StepScope,
} from './step-scope'

const scope = (s: Partial<StepScope>): StepScope => ({ exclude_types: [], approve_types: [], lock_types: [], confirmed: 'skip', ...s })

describe('parseStepScope', () => {
  it('reads an object, drops unknown types and duplicates, and sorts in display order', () => {
    expect(parseStepScope({ exclude_types: ['human', 'bogus', 'ice', 'ice'], approve_types: ['exact_tm'], lock_types: 'ice' }))
      .toEqual(scope({ exclude_types: ['ice', 'human'], approve_types: ['exact_tm'] }))
  })

  it('reads anything that is not a scope object as the empty scope', () => {
    for (const raw of [null, undefined, '{"lock_types":["ice"]}', 42, ['ice'], {}]) {
      expect(parseStepScope(raw)).toEqual(scope({}))
    }
  })
})

describe('defaults and type changes', () => {
  it('starts an AI or hybrid step without human text, a human step with nothing', () => {
    expect(defaultStepScope('ai').exclude_types).toEqual(['human'])
    expect(defaultStepScope('hybrid').exclude_types).toEqual(['human'])
    expect(defaultStepScope('human')).toEqual(scope({}))
  })

  it('clears exclusions for a human step, sets the AI default from human, keeps them between AI types', () => {
    const custom = scope({ exclude_types: ['mt'], approve_types: ['ice'] })
    expect(stepScopeForType(custom, 'ai', 'human')).toEqual(scope({ approve_types: ['ice'] }))
    expect(stepScopeForType(scope({ approve_types: ['ice'] }), 'human', 'hybrid'))
      .toEqual(scope({ exclude_types: ['human'], approve_types: ['ice'] }))
    expect(stepScopeForType(custom, 'ai', 'hybrid')).toBe(custom)
  })
})

describe('stepScopeToWire / toggleStepScope', () => {
  it('leaves empty lists out of the body', () => {
    expect(stepScopeToWire(scope({}))).toEqual({})
    expect(stepScopeToWire(scope({ lock_types: ['ice'] }))).toEqual({ lock_types: ['ice'] })
  })

  it('adds and removes one type in one list only', () => {
    const on = toggleStepScope(scope({ approve_types: ['ice'] }), 'approve_types', 'exact_tm', true)
    expect(on).toEqual(scope({ approve_types: ['exact_tm', 'ice'] }))
    expect(toggleStepScope(on, 'approve_types', 'ice', false)).toEqual(scope({ approve_types: ['exact_tm'] }))
  })
})

describe('stepScopeSummary', () => {
  it('names the few types in scope with "only", approved and locked after', () => {
    const s = scope({
      exclude_types: ['mt', 'exact_tm', 'ice', 'file_import', 'human'],
      approve_types: ['exact_tm', 'ice'],
    })
    expect(stepScopeSummary(s, 'ai')).toBe('Fuzzy TM only · Approve 100%, ICE')
  })

  it('names what is skipped when most types are in scope', () => {
    expect(stepScopeSummary(defaultStepScope('hybrid'), 'hybrid')).toBe('Skip Human')
  })

  it('reads "All segments" for an AI step that leaves nothing out', () => {
    expect(stepScopeSummary(scope({}), 'ai')).toBe('All segments')
  })

  it('says nothing of the AI on a human step, and is empty when nothing is approved or locked', () => {
    expect(stepScopeSummary(scope({ lock_types: ['ice'] }), 'human')).toBe('Lock ICE')
    expect(stepScopeSummary(scope({ approve_types: ['ice', 'exact_tm'] }), 'human')).toBe('Approve 100%, ICE')
    expect(stepScopeSummary(scope({}), 'human')).toBe('')
  })

  it('is empty for the built-in Pre-translation step', () => {
    expect(stepScopeSummary(scope({ approve_types: ['ice'] }), 'pretranslate')).toBe('')
  })
})

describe('stepScopeHints', () => {
  it('says each part in a full sentence, with readable type names', () => {
    const s = scope({
      exclude_types: ['mt', 'exact_tm', 'ice', 'file_import', 'human'],
      approve_types: ['exact_tm', 'ice'],
      lock_types: ['ice'],
    })
    expect(stepScopeHints(s, 'hybrid')).toEqual([
      'Sent to the AI: fuzzy TM.',
      'Approved at start: 100% TM and ICE (101%).',
      'Locked at start: ICE (101%).',
    ])
  })

  it('lists every type in scope, and all segments when none is left out', () => {
    expect(stepScopeHints(defaultStepScope('ai'), 'ai')).toEqual(['Sent to the AI: MT, fuzzy TM, 100% TM, ICE (101%) and file import.'])
    expect(stepScopeHints(scope({}), 'ai')).toEqual(['Sent to the AI: all segments.'])
  })

  it('has no lines when there is no chip', () => {
    expect(stepScopeHints(scope({}), 'human')).toEqual([])
  })
})

describe('confirmed segments', () => {
  it('reads a known choice, and anything else as skip', () => {
    expect(parseStepScope({ confirmed: 'score' }).confirmed).toBe('score')
    expect(parseStepScope({ confirmed: 'rewrite' }).confirmed).toBe('rewrite')
    expect(parseStepScope({ confirmed: 'bogus' }).confirmed).toBe('skip')
    expect(parseStepScope({}).confirmed).toBe('skip')
  })

  it('leaves skip out of the body and sends the others', () => {
    expect(stepScopeToWire(scope({ confirmed: 'skip' }))).toEqual({})
    expect(stepScopeToWire(scope({ confirmed: 'rewrite', approve_types: ['ice'] }))).toEqual({ approve_types: ['ice'], confirmed: 'rewrite' })
  })

  it('goes back to skip when a step stops or starts running AI, and stays between AI types', () => {
    const scored = scope({ exclude_types: ['human'], confirmed: 'score' })
    expect(stepScopeForType(scored, 'ai', 'human').confirmed).toBe('skip')
    expect(stepScopeForType(scope({ confirmed: 'score' }), 'human', 'ai').confirmed).toBe('skip')
    expect(stepScopeForType(scored, 'ai', 'hybrid').confirmed).toBe('score')
  })

  it('shows in the chip and its tooltip of an AI step', () => {
    const s = scope({ exclude_types: ['human'], approve_types: ['exact_tm'], confirmed: 'score' })
    expect(stepScopeSummary(s, 'hybrid')).toBe('Skip Human · Score approved · Approve 100%')
    expect(stepScopeHints(scope({ confirmed: 'rewrite' }), 'ai')).toEqual([
      'Sent to the AI: all segments.',
      'Approved segments: reviewed like segments waiting for review.',
    ])
  })
})
