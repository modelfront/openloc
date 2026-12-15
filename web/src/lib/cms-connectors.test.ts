import { describe, it, expect } from 'vitest'
import { instanceNoun, removeConsequence } from './cms-connectors'

describe('instanceNoun', () => {
  it('names what each connector syncs, and falls back to sources', () => {
    expect(instanceNoun('github')).toEqual(['repo', 'repos'])
    expect(instanceNoun('zendesk')).toEqual(['account', 'accounts'])
    // A listed connector without its own noun, and one the list does not know.
    expect(instanceNoun('figma')).toEqual(['source', 'sources'])
    expect(instanceNoun('gitea')).toEqual(['source', 'sources'])
  })
})

describe('removeConsequence', () => {
  it('says nothing is lost when the connector syncs nothing', () => {
    expect(removeConsequence('github', 0)).toBe('You can add it again at any time.')
  })

  it('says the repos or sources stop and are kept, counting them in the connector\'s own noun', () => {
    expect(removeConsequence('github', 1))
      .toBe('Its repo stops syncing and sending translations until you add it again. Settings and history are kept.')
    expect(removeConsequence('github', 3))
      .toBe('Its 3 repos stop syncing and sending translations until you add it again. Settings and history are kept.')
    expect(removeConsequence('gitea', 1)).toMatch(/^Its source stops syncing/)
    expect(removeConsequence('gitea', 2)).toMatch(/^Its 2 sources stop syncing/)
  })

  it('says a provider\'s keys go', () => {
    expect(removeConsequence('acme', 0, true))
      .toBe('Its API keys are deleted. Engines that use them stop until you choose a new key for them.')
  })
})
