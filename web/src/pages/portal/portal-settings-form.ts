import { z } from 'zod'
import type { PortalSettings } from '@/api'

// The Portal settings form: the settings as the server sends them, with the
// template ids as strings for the pickers.

export const portalSettingsSchema = z.object({
  org_setups: z.array(z.object({
    template_id: z.string().min(1, 'Pick a template'),
    label: z.string().trim().min(1, 'Enter a name'),
    is_default: z.boolean(),
  })),
}).superRefine((v, ctx) => {
  if (v.org_setups.length > 0 && v.org_setups.filter(s => s.is_default).length !== 1) {
    ctx.addIssue({ code: 'custom', path: ['org_setups'], message: 'Mark exactly one setup as the default' })
  }
  v.org_setups.forEach((o, i) => {
    if (o.template_id && v.org_setups.findIndex(x => x.template_id === o.template_id) < i) {
      ctx.addIssue({ code: 'custom', path: ['org_setups', i, 'template_id'], message: 'This template is already listed' })
    }
  })
})

export type PortalSettingsForm = z.infer<typeof portalSettingsSchema>

export function toForm(s: PortalSettings): PortalSettingsForm {
  return {
    org_setups: (s.org_setups ?? []).map(o => ({ template_id: String(o.template_id), label: o.label, is_default: o.is_default })),
  }
}

export function fromForm(v: PortalSettingsForm): PortalSettings {
  return {
    org_setups: v.org_setups.map(o => ({ template_id: Number(o.template_id), label: o.label.trim(), is_default: o.is_default })),
  }
}
