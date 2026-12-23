import { z } from 'zod'
import type { Connection, ConnectionInput, Connector, Extension, ExtensionConfigField } from '@/api'
import { serverFieldError } from '@/lib/server-field-error'
import { licenseKeySetting } from '@/lib/extensions'

/** The connection name's limit on the server. */
export const MAX_CONNECTION_NAME = 100

/**
 * The form's values. Pickers hold strings (a Combobox value), so the
 * template id and the schedule are strings here and numbers on the wire.
 */
export interface ConnectionFormValues {
  name: string
  token: string
  /** Write-only, like the token: blank keeps the saved one. */
  license_key: string
  base_url: string
  config: Record<string, string>
  template_id: string
  source_language: string
  target_languages: string[]
  sync_interval_minutes: string
}

/** Whether the connector has an endpoint setting a connection may override. */
export function hasEndpoint(connector: Pick<Extension, 'settings'>): boolean {
  return connector.settings.some(s => s.key === 'base_url')
}

/** How a connection gets in: a pasted key, or signing in to the content system. */
export type ConnectWith = Connection['auth_kind']

/** Signing in comes first where the server offers it; a saved connection stays what it is. */
export function initialConnectWith(connector: Pick<Connector, 'sign_in'>, saved?: Connection): ConnectWith {
  if (!connector.sign_in) return 'key'
  return saved ? saved.auth_kind : 'sign_in'
}

/** The config fields to fill in: signing in needs no client id. */
export function configFields(connector: Pick<Connector, 'config' | 'sign_in'>, how: ConnectWith): ExtensionConfigField[] {
  return how === 'sign_in' ? connector.config.filter(f => f.key !== connector.sign_in?.key_field) : connector.config
}

/** A field with a default is never empty on the server: a blank value takes the default. */
function mustFill(f: ExtensionConfigField): boolean {
  return !!f.required && !f.default
}

function configRule(f: ExtensionConfigField) {
  if (!mustFill(f)) return z.string()
  return z.string().trim().min(1, f.type === 'select' ? 'Pick one.' : `Enter the ${f.label.toLowerCase()}.`)
}

const TARGETS_MESSAGE = 'Pick at least one target language other than the source.'

/**
 * The schema for one connector. The token is required only on create: an empty
 * one on edit keeps the saved token. Signing in asks for neither the token nor
 * the address: both come back with it.
 */
export function connectionSchema(connector: Pick<Connector, 'config' | 'settings' | 'needs_base_url' | 'sign_in'>, isCreate: boolean, how: ConnectWith = 'key') {
  const key = how === 'key'
  const endpointRequired = key && !!connector.needs_base_url
  const tokenLabel = connector.settings.find(s => s.key === 'token')?.label || 'Access token'
  return z.object({
    name: z.string().trim()
      .min(1, 'Enter a name.')
      .max(MAX_CONNECTION_NAME, `The name must be at most ${MAX_CONNECTION_NAME} characters.`),
    token: isCreate && key ? z.string().trim().min(1, `Enter the ${tokenLabel.toLowerCase()}.`) : z.string(),
    license_key: z.string(),
    base_url: z.string().trim()
      .refine(v => v !== '' || !endpointRequired, 'Enter the address.')
      .refine(v => v === '' || v.startsWith('https://'), 'The endpoint must be an https address.'),
    config: z.object(Object.fromEntries(configFields(connector, how).map(f => [f.key, configRule(f)]))),
    template_id: z.string().min(1, 'Pick the template new projects are created from.'),
    source_language: z.string().min(1, 'Pick the source language.'),
    target_languages: z.array(z.string()).min(1, TARGETS_MESSAGE),
    sync_interval_minutes: z.string(),
  // An empty list already fails `min` with the same message.
  }).refine(v => v.target_languages.length === 0 || v.target_languages.some(t => t !== v.source_language), {
    path: ['target_languages'],
    message: TARGETS_MESSAGE,
  })
}

/** A new connection starts from the connector's defaults; a saved one from its values. */
export function connectionDefaults(connector: Pick<Extension, 'config'>, saved?: Connection): ConnectionFormValues {
  const config: Record<string, string> = {}
  for (const f of connector.config) {
    config[f.key] = saved?.config[f.key] ?? f.default ?? (f.type === 'bool' ? 'false' : '')
  }
  return {
    name: saved?.name ?? '',
    token: '',
    license_key: '',
    base_url: saved?.base_url ?? '',
    config,
    template_id: saved?.template_id ? String(saved.template_id) : '',
    source_language: saved?.source_language ?? '',
    target_languages: saved?.target_languages ?? [],
    sync_interval_minutes: String(saved?.sync_interval_minutes ?? 60),
  }
}

/**
 * The request body. Only the connector's declared config keys are sent, and
 * a license key only when the connector asks for one and it was typed.
 */
export function toConnectionInput(extId: string, connector: Pick<Connector, 'config' | 'settings' | 'sign_in'>, v: ConnectionFormValues, how: ConnectWith = 'key'): ConnectionInput {
  const key = how === 'key'
  const license = v.license_key.trim()
  return {
    ext_id: extId,
    name: v.name.trim(),
    token: key ? v.token.trim() : '',
    ...(licenseKeySetting(connector.settings) && license ? { license_key: license } : {}),
    base_url: key ? v.base_url.trim() : '',
    config: Object.fromEntries(configFields(connector, how).map(f => [f.key, (v.config[f.key] ?? '').trim()])),
    template_id: Number(v.template_id),
    source_language: v.source_language,
    target_languages: v.target_languages.filter(t => t !== v.source_language),
    sync_interval_minutes: Number(v.sync_interval_minutes),
  }
}

const FORM_FIELDS = new Set(['name', 'token', 'license_key', 'base_url', 'template_id', 'source_language', 'target_languages', 'sync_interval_minutes'])

/**
 * The form field a server error names (`name`, `config.<key>`, …), or null
 * when it names none the form shows (signing in hides some): the caller shows
 * that one above the submit instead.
 */
export function serverErrorField(err: unknown, connector: Pick<Connector, 'config' | 'sign_in'>, how: ConnectWith = 'key'): { field: string | null; message: string } | null {
  const e = serverFieldError(err)
  if (!e) return null
  const f = e.field
  const hidden = how === 'sign_in' && (f === 'token' || f === 'base_url')
  if (f && FORM_FIELDS.has(f) && !hidden) return { field: f, message: e.message }
  if (f?.startsWith('config.') && configFields(connector, how).some(c => `config.${c.key}` === f)) return { field: f, message: e.message }
  return { field: null, message: e.message }
}
