import type { MemberPageItem, OrgSettings } from '@/api'
import { orgBands } from '@/test/fixtures/analysis'

/** A customer as the People lists send them; `over` changes what a test needs. */
export const customer = (id: number, over: Partial<MemberPageItem> = {}): MemberPageItem => ({
  id, name: `Customer ${id}`, email: `c${id}@example.com`, role: 'customer', roles: ['customer'],
  created_at: '2026-11-01T10:00:00Z', language_pairs: [], limits: { steps: [], domains: [] },
  disabled_at: null, disabled_reason: null, previous_email: null, two_step_enabled: false,
  portal_human: null, joined_via: 'invite', status: { status: 'active', on_hold_until: null, note: null }, ...over,
})

/** The org settings with an open email domain whose customers may use AI workflows only. */
export const domainSettings = (over: Partial<OrgSettings> = {}): OrgSettings => ({
  open_registration: true, domain: 'example.com', domain_portal_human: false, count_numbers_as_words: false,
  analysis_bands: orgBands(), ...over,
})
