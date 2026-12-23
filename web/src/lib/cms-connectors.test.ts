import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { CMS_CONNECTORS, instanceNoun, removeConsequence, setupGuidePath } from './cms-connectors'
import { extractHeadings } from './markdown-headings'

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

describe('setupGuidePath', () => {
  it('leads to the connector\'s steps, and nowhere for one without steps', () => {
    expect(setupGuidePath('salesforce')).toBe('/docs/guides/integrations#connect-salesforce-knowledge')
    expect(setupGuidePath('github')).toBeUndefined()
    expect(setupGuidePath('gitea')).toBeUndefined()
  })

  it('names only headings the help page has', () => {
    const page = readFileSync(join(__dirname, '../../../internal/productdocs/content/guides/integrations.md'), 'utf8')
    const ids = extractHeadings(page).map(h => h.id)
    const guides = CMS_CONNECTORS.flatMap(c => c.guide ?? [])
    expect(guides).not.toHaveLength(0)
    expect(ids).toEqual(expect.arrayContaining(guides))
  })
})
