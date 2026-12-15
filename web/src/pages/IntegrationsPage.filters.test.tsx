import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { screen, cleanup, within, waitFor } from '@testing-library/react'
import type { UserEvent } from '@testing-library/user-event'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(),
    listAIVendors: vi.fn(), listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(),
  }
})

import { URL_PARAM_DEBOUNCE_MS } from '@/hooks/useDebouncedUrlParam'
import {
  BUILT_IN_IDS, EVERYTHING, EVERYTHING_COUNT, location, rowIds, setupIntegrationsPage as setup,
} from '@/test/integrations-page'

/** The language model providers' engine rows: each one translates, scores and post-edits. */
const LLM = ['openai', 'claude', 'azure', 'gemini', 'langdock']

/** Opens a filter chip and picks one of its options. */
async function pick(user: UserEvent, param: string, value: string) {
  await user.click(screen.getByTestId(`filter-${param}`))
  await user.click(await screen.findByTestId(`filter-${param}-${value}`))
}

/** What the chips read, in bar order. */
const chips = () => within(screen.getByTestId('integration-filter-bar')).getAllByTestId(/^filter-[a-z]+$/).map(c => c.textContent)

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

describe('IntegrationsPage — filter chips', () => {
  it('opens on the whole list, every chip on All, with nothing to clear', async () => {
    setup(EVERYTHING)
    expect(await rowIds()).toHaveLength(EVERYTHING_COUNT)
    expect(chips()).toEqual(['Show:All', 'Type:All'])
    expect(screen.queryByTestId('filter-trust')).not.toBeInTheDocument()
    expect(screen.getByTestId('integration-search')).toHaveValue('')
    expect(screen.queryByTestId('integration-filters-clear')).not.toBeInTheDocument()
  })

  it('offers the five types in order under Type', async () => {
    const user = setup(EVERYTHING)
    await rowIds()
    await user.click(screen.getByTestId('filter-type'))
    await screen.findByTestId('filter-type-mt')
    expect(screen.getAllByTestId(/^filter-type-/).map(o => [o.dataset.testid, o.textContent])).toEqual([
      ['filter-type-mt', 'MT'], ['filter-type-qe', 'QE'], ['filter-type-ape', 'APE'],
      ['filter-type-assistant', 'Assistant'], ['filter-type-content', 'Content'],
    ])
  })

  it.each([
    ['type', 'mt', 'Type:MT', [...LLM, 'deepl', 'google']],
    ['type', 'qe', 'Type:QE', [...LLM, 'acme', 'fresh']],
    ['type', 'ape', 'Type:APE', [...LLM, 'acme']],
    ['type', 'assistant', 'Type:Assistant', ['openai-assistant', 'claude-assistant', 'azure-assistant', 'gemini-assistant', 'langdock-assistant']],
    ['type', 'content', 'Type:Content', ['github', 'zendesk', 'gitea']],
    ['show', 'added', 'Show:Added', [...BUILT_IN_IDS, 'acme', 'github', 'gitea']],
    ['show', 'not_added', 'Show:Not added', ['fresh', 'zendesk']],
  ])('%s = %s narrows the list and writes itself in the address', async (param, value, label, ids) => {
    const user = setup(EVERYTHING)
    await rowIds()
    await pick(user, param, value)
    await waitFor(() => expect(location()).toBe(`/integrations?${param}=${value}`))
    expect(await rowIds()).toEqual(ids)
    expect(screen.getByTestId(`filter-${param}`)).toHaveTextContent(label)
    // The pick closes the list of options.
    await waitFor(() => expect(screen.queryByTestId(`filter-${param}-${value}`)).not.toBeInTheDocument())
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (1)')
  })

  it('adds a second filter to the first, and the list keeps only what passes both', async () => {
    const user = setup({ ...EVERYTHING, at: '/integrations?type=content' })
    expect(await rowIds()).toEqual(['github', 'zendesk', 'gitea'])
    await pick(user, 'show', 'added')
    await waitFor(() => expect(location()).toBe('/integrations?type=content&show=added'))
    expect(await rowIds()).toEqual(['github', 'gitea'])
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (2)')
    // A second pick in the same chip replaces the first.
    await pick(user, 'type', 'ape')
    await waitFor(() => expect(location()).toBe('/integrations?type=ape&show=added'))
    expect(await rowIds()).toEqual([...LLM, 'acme'])
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (2)')
  })

  it('takes one filter off with its All option, and keeps the others', async () => {
    const user = setup({ ...EVERYTHING, at: '/integrations?type=content&show=added' })
    expect(await rowIds()).toEqual(['github', 'gitea'])
    await user.click(screen.getByTestId('filter-show'))
    await screen.findByTestId('filter-show-added')
    await user.click(screen.getByRole('button', { name: 'All' }))
    await waitFor(() => expect(location()).toBe('/integrations?type=content'))
    expect(await rowIds()).toEqual(['github', 'zendesk', 'gitea'])
    expect(chips()).toEqual(['Show:All', 'Type:Content'])
  })

  it('opens on the filters the address names', async () => {
    setup({ ...EVERYTHING, at: '/integrations?type=qe&show=added&q=acm' })
    expect(await rowIds()).toEqual(['acme'])
    expect(chips()).toEqual(['Show:Added', 'Type:QE'])
    expect(screen.getByTestId('integration-search')).toHaveValue('acm')
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (3)')
  })

  it('ignores a filter value the bar does not offer', async () => {
    setup({ ...EVERYTHING, at: '/integrations?type=store&show=custom' })
    expect(await rowIds()).toHaveLength(EVERYTHING_COUNT)
    expect(chips()).toEqual(['Show:All', 'Type:All'])
    expect(screen.queryByTestId('integration-filters-clear')).not.toBeInTheDocument()
  })

  it.each(['trust=verified', 'type=ai', 'type=translation', 'trust=community&type=ai'])(
    'ignores %s in the address: the whole list, with nothing to clear', async query => {
      setup({ ...EVERYTHING, at: `/integrations?${query}` })
      expect(await rowIds()).toHaveLength(EVERYTHING_COUNT)
      expect(chips()).toEqual(['Show:All', 'Type:All'])
      expect(screen.queryByTestId('integration-filters-clear')).not.toBeInTheDocument()
    })

  it('keeps the filters it knows beside one it does not', async () => {
    setup({ ...EVERYTHING, at: '/integrations?trust=official&show=not_added' })
    expect(await rowIds()).toEqual(['fresh', 'zendesk'])
    expect(chips()).toEqual(['Show:Not added', 'Type:All'])
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (1)')
  })

  it('says so when nothing matches, and keeps the filters in reach', async () => {
    // Without the store, every QE integration is a built-in provider, so none is left to add.
    setup({ at: '/integrations?type=qe&show=not_added' })
    expect(await screen.findByText('No integrations match these filters.')).toBeInTheDocument()
    expect(screen.queryByTestId('integration-row')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('integration-filter-bar')).getByTestId('filter-type')).toHaveTextContent('Type:QE')
  })
})

describe('IntegrationsPage — search and Clear filters', () => {
  it('searches by part of the name, whatever the case, and writes it in the address', async () => {
    const user = setup(EVERYTHING)
    await rowIds()
    await user.type(screen.getByTestId('integration-search'), 'GIT')
    await waitFor(() => expect(location()).toBe('/integrations?q=GIT'))
    expect(await rowIds()).toEqual(['github', 'gitea'])
    expect(screen.getByTestId('integration-filters-clear')).toHaveTextContent('Clear filters (1)')
  })

  it('searches inside the filtered list', async () => {
    const user = setup({ ...EVERYTHING, at: '/integrations?show=added' })
    await rowIds()
    await user.type(screen.getByTestId('integration-search'), 'assistant')
    await waitFor(() => expect(location()).toBe('/integrations?show=added&q=assistant'))
    expect(await rowIds()).toEqual(['openai-assistant', 'claude-assistant', 'azure-assistant', 'gemini-assistant', 'langdock-assistant'])
  })

  it('goes back to the whole list when the search is emptied', async () => {
    const user = setup({ ...EVERYTHING, at: '/integrations?q=git' })
    expect(await rowIds()).toEqual(['github', 'gitea'])
    await user.clear(screen.getByTestId('integration-search'))
    await waitFor(() => expect(location()).toBe('/integrations'))
    expect(await rowIds()).toHaveLength(EVERYTHING_COUNT)
  })

  it('Clear filters clears the chips and the search, and they stay cleared', async () => {
    const user = setup({ ...EVERYTHING, at: '/integrations?q=git&type=content&show=added' })
    expect(await rowIds()).toEqual(['github', 'gitea'])
    await user.click(screen.getByTestId('integration-filters-clear'))
    await waitFor(() => expect(location()).toBe('/integrations'))
    // Past the search debounce.
    await new Promise(r => setTimeout(r, URL_PARAM_DEBOUNCE_MS + 100))

    expect(location()).toBe('/integrations')
    expect(screen.getByTestId('integration-search')).toHaveValue('')
    expect(chips()).toEqual(['Show:All', 'Type:All'])
    expect(await rowIds()).toHaveLength(EVERYTHING_COUNT)
    expect(screen.queryByTestId('integration-filters-clear')).not.toBeInTheDocument()
  })
})
