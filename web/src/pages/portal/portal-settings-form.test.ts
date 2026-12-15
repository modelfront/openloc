import { describe, it, expect } from 'vitest'
import type { PortalSettings } from '@/api'
import { fromForm, portalSettingsSchema, toForm, type PortalSettingsForm } from './portal-settings-form'

const settings: PortalSettings = {
  org_setups: [
    { template_id: 7, label: 'General', is_default: true, template_name: 'Raw MT', mt_router_id: 2, mt_router_name: 'Main' },
    { template_id: 8, label: 'Legal', is_default: false },
  ],
}

const issues = (v: PortalSettingsForm) => {
  const r = portalSettingsSchema.safeParse(v)
  return r.success ? [] : r.error.issues.map(i => i.message)
}

describe('portal settings form', () => {
  it('round-trips the settings the server needs, dropping the read-only names', () => {
    expect(fromForm(toForm(settings))).toEqual({
      ...settings,
      org_setups: [
        { template_id: 7, label: 'General', is_default: true },
        { template_id: 8, label: 'Legal', is_default: false },
      ],
    })
  })

  it('accepts a complete setup', () => {
    expect(issues(toForm(settings))).toEqual([])
  })

  it('asks for exactly one default setup', () => {
    const form = toForm(settings)
    form.org_setups[1].is_default = true
    expect(issues(form)).toContain('Mark exactly one setup as the default')
  })

  it('saves a portal that is not set up yet', () => {
    expect(issues(toForm({ ...settings, org_setups: [] }))).toEqual([])
  })

  it('refuses a template listed twice, on the second row', () => {
    const form = toForm(settings)
    form.org_setups[1].template_id = form.org_setups[0].template_id
    const r = portalSettingsSchema.safeParse(form)
    expect(r.success).toBe(false)
    expect(r.error?.issues.find(i => i.message === 'This template is already listed')?.path).toEqual(['org_setups', 1, 'template_id'])
  })
})
