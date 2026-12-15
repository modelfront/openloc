import { describe, expect, it } from 'vitest'
import type { FilterProfile } from '@/api'
import { orgDefaultInEffect } from './useFilterProfiles'

const p = (id: number, over: Partial<FilterProfile>): FilterProfile => ({ id, name: `P${id}`, format: 'po', builtin: false, org_default: false, ...over } as FilterProfile)
const DEFAULT = p(1, { builtin: true, builtin_key: 'builtin:po-default@1' })
const PLAIN = p(2, { builtin: true, builtin_key: 'builtin:po-plain@1' })
const OWN = p(3, {})

describe('orgDefaultInEffect', () => {
  it('is the configuration set as the org default', () => {
    expect(orgDefaultInEffect([DEFAULT, PLAIN, { ...OWN, org_default: true }])?.id).toBe(3)
    expect(orgDefaultInEffect([DEFAULT, { ...PLAIN, org_default: true }, OWN])?.id).toBe(2)
  })

  it('is the Default built-in while none is set', () => {
    expect(orgDefaultInEffect([PLAIN, OWN, DEFAULT])?.id).toBe(1)
  })

  it('is nothing for a list with neither', () => {
    expect(orgDefaultInEffect([PLAIN, OWN])).toBeUndefined()
  })
})
