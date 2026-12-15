import { describe, it, expect } from 'vitest'
import { ApiError } from '@/api'
import type { Connection, ExtensionConfigField } from '@/api'
import { connectionDefaults, connectionSchema, serverErrorField, toConnectionInput, type ConnectionFormValues } from './connection-form'

const config: ExtensionConfigField[] = [
  { key: 'repo', label: 'Repository', type: 'string', required: true },
  { key: 'branch', label: 'Branch', type: 'string', required: true, default: 'main' },
  { key: 'draft', label: 'Open as draft', type: 'bool' },
  { key: 'mode', label: 'Mode', type: 'select', options: [{ value: 'pr', label: 'Pull request' }] },
]
const connector = { config, settings: [] }

function values(over: Partial<ConnectionFormValues> = {}): ConnectionFormValues {
  return {
    name: 'Docs', token: 'tok', license_key: '', base_url: '', config: { repo: 'acme/docs', branch: '', draft: 'false', mode: '' },
    template_id: '4', source_language: 'en', target_languages: ['de'], sync_interval_minutes: '60', ...over,
  }
}

function errorsOf(isCreate: boolean, v: ConnectionFormValues) {
  const r = connectionSchema(connector, isCreate).safeParse(v)
  return r.success ? [] : r.error.issues.map(i => i.path.join('.'))
}

describe('connectionSchema', () => {
  it('accepts a filled form', () => {
    expect(errorsOf(true, values())).toEqual([])
  })

  it('requires a config field with no default, but not one the server fills in', () => {
    expect(errorsOf(true, values({ config: { repo: ' ', branch: '', draft: 'false', mode: '' } }))).toEqual(['config.repo'])
  })

  it('requires the token on create only: an empty one on edit keeps the saved token', () => {
    expect(errorsOf(true, values({ token: '' }))).toEqual(['token'])
    expect(errorsOf(false, values({ token: '' }))).toEqual([])
  })

  it('wants a target other than the source', () => {
    expect(errorsOf(true, values({ target_languages: ['en'] }))).toEqual(['target_languages'])
    expect(errorsOf(true, values({ target_languages: [] }))).toEqual(['target_languages'])
  })

  it('takes only an https endpoint', () => {
    expect(errorsOf(true, values({ base_url: 'http://git.example.com' }))).toEqual(['base_url'])
    expect(errorsOf(true, values({ base_url: 'https://git.example.com' }))).toEqual([])
  })

  it('requires a template and a source language', () => {
    expect(errorsOf(true, values({ template_id: '', source_language: '', target_languages: ['de'] }))).toEqual(['template_id', 'source_language'])
  })
})

describe('connectionDefaults', () => {
  it('starts a new connection from the manifest defaults, a bool as "false"', () => {
    expect(connectionDefaults(connector).config).toEqual({ repo: '', branch: 'main', draft: 'false', mode: '' })
    expect(connectionDefaults(connector).sync_interval_minutes).toBe('60')
  })

  it('starts an edit from the saved values and never from the token', () => {
    const saved = {
      name: 'Docs', base_url: '', config: { repo: 'acme/docs', branch: 'dev', draft: 'true', mode: 'pr' },
      template_id: 4, source_language: 'en', target_languages: ['de', 'fr'], sync_interval_minutes: 0,
    } as unknown as Connection
    const d = connectionDefaults(connector, saved)
    expect(d).toMatchObject({ name: 'Docs', token: '', template_id: '4', sync_interval_minutes: '0', target_languages: ['de', 'fr'] })
    expect(d.config).toEqual(saved.config)
  })
})

describe('toConnectionInput', () => {
  it('sends numbers as numbers, trimmed text and only the declared config keys', () => {
    const v = values({ name: ' Docs ', token: ' tok ', config: { repo: ' acme/docs ', branch: '', draft: 'true', mode: 'pr', stray: 'x' } })
    expect(toConnectionInput('github', connector, v)).toEqual({
      ext_id: 'github', name: 'Docs', token: 'tok', base_url: '',
      config: { repo: 'acme/docs', branch: '', draft: 'true', mode: 'pr' },
      template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
    })
  })

  it('sends a typed license key only to a connector that asks for one; blank keeps the saved one', () => {
    const licensed = { config, settings: [{ key: 'license_key', label: 'License key', secret: true }] }
    expect(toConnectionInput('github', licensed, values({ license_key: ' lic-1 ' })).license_key).toBe('lic-1')
    expect(toConnectionInput('github', licensed, values({ license_key: '  ' }))).not.toHaveProperty('license_key')
    expect(toConnectionInput('github', connector, values({ license_key: 'lic-1' }))).not.toHaveProperty('license_key')
  })
})

describe('serverErrorField', () => {
  const apiError = (field?: string) => new ApiError(400, 'Bad', { error: { message: 'Bad', field } })

  it('maps a form field and a declared config key', () => {
    expect(serverErrorField(apiError('token'), connector)?.field).toBe('token')
    expect(serverErrorField(apiError('config.repo'), connector)?.field).toBe('config.repo')
  })

  it('leaves a field the form does not show to the form-level error', () => {
    expect(serverErrorField(apiError('ext_id'), connector)?.field).toBeNull()
    expect(serverErrorField(apiError('config.unknown'), connector)?.field).toBeNull()
    expect(serverErrorField(apiError(), connector)?.field).toBeNull()
  })
})
