import { describe, it, expect } from 'vitest'
import { sendsDataTo } from './extensions'

describe('sendsDataTo', () => {
  it('lists fixed hosts as they are', () => {
    expect(sendsDataTo(['api.example.com', 'cdn.example.com'])).toBe('api.example.com, cdn.example.com')
  })

  it('names the endpoint template in words, by default the key endpoint', () => {
    expect(sendsDataTo(['{settings.base_url}', 'api.example.com'])).toBe('the endpoint set on its key, api.example.com')
  })

  it('takes the words for the endpoint from the caller', () => {
    expect(sendsDataTo(['{settings.base_url}'], 'the endpoint set on the connection')).toBe('the endpoint set on the connection')
  })
})
