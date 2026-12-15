import { describe, it, expect } from 'vitest'
import { modelsEmptyText, tokenOptionsFor, vendorForToken } from './model-selection'
import type { AIVendorStatus } from '../../api'

// An empty model dropdown has two very different causes, and the user can only
// act on one of them. Each gets its own sentence, so a rejected key never looks
// identical to a key with nothing to offer.
describe('modelsEmptyText', () => {
  const vendor = (over: Partial<AIVendorStatus> = {}) =>
    ({ provider: 'claude', connected: true, tokens: [], connections: [], models: [], ...over }) as AIVendorStatus

  it('explains a failed vendor call so the user knows the key is the problem', () => {
    expect(modelsEmptyText(vendor({ models_error: 'The API key was rejected.' })))
      .toBe('The API key was rejected.')
  })

  it('falls back to the generic line when nothing failed', () => {
    expect(modelsEmptyText(vendor())).toBe('No models available for this key')
  })

  it('handles a vendor that has not loaded yet', () => {
    expect(modelsEmptyText(undefined)).toBe('No models available for this key')
  })
})

// An Azure key reaches only the deployments of its own resource, so its model
// list is its connection's, never the union across connections.
describe('vendorForToken', () => {
  const model = (id: string) => ({ id, label: id, params: [] })
  const azure = {
    provider: 'azure', display_name: 'Microsoft Azure', settings: [], connected: true, models: [],
    tokens: [
      { id: 1, connection_id: 10, name: 'EU', key_last4: '', purpose: 'engine', created_at: '', has_license_key: false },
      { id: 2, connection_id: 20, name: 'US', key_last4: '', purpose: 'engine', created_at: '', has_license_key: false },
    ],
    connections: [
      { id: 10, provider: 'azure', name: 'EU', base_url: '', token_count: 1, created_at: '', deployments: [{ name: 'eu-gpt5', base_model: 'gpt-5' }], models: [model('eu-gpt5')] },
      { id: 20, provider: 'azure', name: 'US', base_url: '', token_count: 1, created_at: '', deployments: [], models: [model('us-4o')] },
    ],
  } as AIVendorStatus
  const openai = { provider: 'openai', connected: true, tokens: [{ id: 3, connection_id: 30 }], connections: [], models: [model('gpt-5')] } as unknown as AIVendorStatus

  it("narrows an Azure vendor's models to the token's own connection", () => {
    expect(vendorForToken([azure, openai], 1)?.models.map(m => m.id)).toEqual(['eu-gpt5'])
    expect(vendorForToken([azure, openai], 2)?.models.map(m => m.id)).toEqual(['us-4o'])
  })

  it("keeps any other vendor's fetched model list", () => {
    expect(vendorForToken([azure, openai], 3)?.models.map(m => m.id)).toEqual(['gpt-5'])
  })
})

// An engine runs only on an engine key: the assistant's keys (often a copy of
// the engine key, with the same name) are never offered.
describe('tokenOptionsFor', () => {
  it('offers only engine keys', () => {
    const claude = {
      provider: 'claude', display_name: 'Claude', settings: [], connected: true, models: [], connections: [],
      tokens: [
        { id: 1, connection_id: 10, name: 'Default', key_last4: '', purpose: 'engine', created_at: '', has_license_key: false },
        { id: 2, connection_id: 10, name: 'Default', key_last4: '', purpose: 'assistant', created_at: '', has_license_key: false },
      ],
    } as AIVendorStatus
    expect(tokenOptionsFor([claude]).map(o => o.value)).toEqual(['1'])
  })
})
