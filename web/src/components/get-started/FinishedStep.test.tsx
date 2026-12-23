// A finished step of the Start card expands to the choices it had while it was
// open, with what is done marked and nothing left to skip.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, useLocation } from 'react-router-dom'
import type { GetStartedStatus, GetStartedStep } from '@/api/get-started'

const getMe = vi.hoisted(() => vi.fn())
vi.mock('@/api', async importOriginal => ({ ...(await importOriginal<object>()), getMe }))
const getGetStarted = vi.hoisted(() => vi.fn())
vi.mock('@/api/get-started', async importOriginal => ({ ...(await importOriginal<object>()), getGetStarted }))

import { GetStartedCard } from './GetStartedCard'
import { useGetStarted } from '@/hooks/useGetStarted'
import { currentTrip, endTrip, hasGuide } from '@/lib/get-started'

function Card() {
  const { data } = useGetStarted()
  return hasGuide(data) ? <GetStartedCard status={data} /> : null
}

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function renderCard(steps: GetStartedStep[], over: Partial<GetStartedStatus> = {}) {
  getGetStarted.mockResolvedValue({
    audience: 'admin', hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false, translation_ready: true, translation_provider: 'openai', ai_review: true, has_project: true, steps, ...over,
  } satisfies GetStartedStatus)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/start']}><Card /><Where /></MemoryRouter>
    </QueryClientProvider>,
  )
}
const expand = async (id: string) => {
  await userEvent.click(await screen.findByTestId(`get-started-toggle-${id}`))
  return within(screen.getByTestId(`get-started-step-${id}`))
}
const where = () => screen.getByTestId('where')

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ id: 1, role: 'owner', tenant_kind: 'customer' })
  endTrip()
})

describe('a finished step', () => {
  it('starts closed when all of it works; a click opens it and a second click closes it', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }])
    const toggle = await screen.findByTestId('get-started-toggle-ai')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('get-started-own-key')).toBeNull()
    await userEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('get-started-own-key')).toBeVisible()
    await userEvent.click(toggle)
    expect(screen.queryByTestId('get-started-own-key')).toBeNull()
  })

  it.each([
    ['no key for translation', { translation_ready: false, translation_provider: undefined }],
    ['a rejected assistant key', { assistant_ready: false, assistant_key_rejected: true }],
    ['a credit that still runs the projects beside an own key', { translation_on_credit: true, translation_provider: 'claude' }],
  ] as [string, Partial<GetStartedStatus>][])('Set up AI starts open with %s, and the arrow hides all of it', async (_, over) => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }], { trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, ...over })
    const toggle = await screen.findByTestId('get-started-toggle-ai')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const parts = ['get-started-own-key', 'get-started-translation-key', 'get-started-trial-assistant', 'get-started-trial-translation']
    for (const part of parts) expect(screen.getByTestId(part)).toBeVisible()
    await userEvent.click(toggle)
    for (const part of [...parts, 'get-started-ai-notice']) expect(screen.queryByTestId(part)).toBeNull()
  })

  it('Set up AI starts closed once the key for translation is skipped, says Skipped there, and offers no second skip', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }], { translation_ready: false, translation_provider: undefined, translation_skipped: true })
    expect(await screen.findByTestId('get-started-toggle-ai')).toHaveAttribute('aria-expanded', 'false')
    const option = within((await expand('ai')).getByTestId('get-started-translation-key'))
    expect(option.getByText('· Skipped')).toBeInTheDocument()
    expect(option.getAllByRole('button').map(b => b.textContent)).toEqual(['Add a key'])
  })

  it('keeps the number of a finished step, with a check after the title of a done one only', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }, { id: 'mcp', state: 'skipped' }, { id: 'integrations', state: 'todo' }])
    const step = (id: string) => screen.getByTestId(`get-started-step-${id}`)
    await screen.findByTestId('get-started-step-ai')
    for (const [i, id] of ['ai', 'mcp', 'integrations'].entries()) {
      expect(within(step(id)).getByText(String(i + 1))).toBeInTheDocument()
      expect(within(step(id)).getByRole('heading', { name: `Step ${i + 1} of 3` })).toBeInTheDocument()
    }
    expect(step('ai').querySelector('.lucide-check')).not.toBeNull()
    expect(step('mcp').querySelector('.lucide-check')).toBeNull()
    expect(step('mcp')).toHaveTextContent('Connect MCP · Skipped')
  })

  it('ticks the own key and still leads to the keys, without a trip', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }])
    const step = await expand('ai')
    const own = within(step.getByTestId('get-started-own-key'))
    expect(own.getByText('Done')).toBeInTheDocument()
    expect(step.queryByTestId('get-started-ai-needed')).toBeNull()
    await userEvent.click(own.getByRole('button', { name: 'Manage keys' }))
    expect(where()).toHaveTextContent('/integrations?type=assistant')
    expect(currentTrip()).toBeNull()
  })

  it('ticks both keys\' blocks while their trial AI credits are on, with no key added', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }], { trial_ai_credit: true, trial_ai_credit_cents: 2000, trial_ai_credit_translation_cents: 2000, trial_ai_credit_assistant_on: true, trial_ai_credit_translation_on: true, translation_provider: undefined })
    const step = await expand('ai')
    expect(step.getByTestId('get-started-trial-assistant')).toHaveTextContent('You added $20 free credit. Manage')
    expect(step.getByTestId('get-started-trial-translation')).toHaveTextContent('You added $20 free credit. Manage')
    expect(step.queryByTestId('get-started-skip-translation')).toBeNull()
    for (const id of ['get-started-own-key', 'get-started-translation-key']) expect(within(step.getByTestId(id)).getByText('Done')).toBeInTheDocument()
    expect(within(step.getByTestId('get-started-own-key')).getByRole('button', { name: 'Add a key' })).toBeInTheDocument()
  })

  it('offers both trial AI credits beside own keys that work', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }], { trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000 })
    const step = await expand('ai')
    expect(step.getByTestId('get-started-trial-assistant')).toHaveTextContent(/^\$10 free credit$/)
    expect(step.getByTestId('get-started-trial-translation')).toHaveTextContent(/^\$10 free credit$/)
  })

  it('starts open when the credit for translation is used up, and says so', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }], {
      trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, trial_ai_credit_translation_on: true, trial_ai_credit_translation_used_up: true,
      translation_ready: false, translation_provider: undefined,
    })
    expect(await screen.findByTestId('get-started-toggle-ai')).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent('$10 free credit used up. Manage')
    expect(screen.getByTestId('get-started-trial-assistant')).toHaveTextContent('You added $10 free credit. Manage')
    expect(screen.getByTestId('get-started-ai-notice')).toHaveTextContent('AI cannot translate: the free credit for translation is used up. Add your own key for translation.')
  })

  it('stays open on the assistant\'s credit alone, offering the credit for translation', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }], {
      trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, translation_ready: false, translation_provider: undefined,
    })
    expect(await screen.findByTestId('get-started-toggle-ai')).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('get-started-trial-assistant')).toHaveTextContent('You added $10 free credit. Manage')
    expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent(/^No key\? \$10 free credit$/)
    expect(screen.getByTestId('get-started-skip-translation')).toBeInTheDocument()
  })

  it('the connected MCP step says so and offers nothing more', async () => {
    renderCard([{ id: 'mcp', state: 'done' }], { mcp_connected: true })
    await expand('mcp')
    const step = screen.getByTestId('get-started-step-mcp')
    expect(within(step).getByText('Connected')).toBeInTheDocument()
    expect(within(step).getAllByRole('button').map(b => b.getAttribute('data-testid'))).toEqual(['get-started-toggle-mcp'])
  })

  it('the connected Store step says so and offers nothing more', async () => {
    renderCard([{ id: 'store', state: 'done' }])
    const step = await expand('store')
    expect(step.getByText('Connected', { selector: 'span' })).toBeInTheDocument()
    expect(step.queryByTestId('get-started-store-connect')).toBeNull()
    expect(step.queryByTestId('get-started-skip-store')).toBeNull()
  })

  it.each([
    ['both ways to make another', {}, ['Ask the assistant', 'New project']],
    ['only the page while the assistant is off', { assistant_ready: false }, ['New project']],
  ])('the done project step says Created and offers %s', async (_, over, buttons) => {
    renderCard([{ id: 'project', state: 'done' }], over)
    const step = await expand('project')
    const body = within(step.getByTestId('get-started-project-done'))
    expect(body.getByText('Created')).toBeInTheDocument()
    expect(body.getAllByRole('button').map(b => b.textContent)).toEqual(buttons)
  })

  it('the done integrations step says Installed and leads to Integrations', async () => {
    renderCard([{ id: 'integrations', state: 'done' }])
    const step = await expand('integrations')
    expect(step.getByText('Installed')).toBeInTheDocument()
    expect(step.queryByTestId('get-started-skip-integrations')).toBeNull()
    await userEvent.click(step.getByRole('button', { name: 'Open Integrations' }))
    expect(where()).toHaveTextContent(/^\/integrations$/)
  })

  it.each([
    ['store', 'get-started-store-connect', 'get-started-skip-store', '/integrations-store'],
    ['integrations', 'get-started-open-integrations', 'get-started-skip-integrations', '/integrations'],
    ['mcp', 'get-started-mcp-setup', 'get-started-skip-mcp', '/mcp-settings'],
    ['invite', 'get-started-invite', 'get-started-skip-invite', '/org/people/team'],
  ] as const)('a skipped %s step can still be done, with no second skip, no done mark and no primary button', async (id, button, skip, path) => {
    renderCard([{ id, state: 'skipped' }])
    const step = await expand(id)
    expect(step.queryByTestId(skip)).toBeNull()
    expect(step.getByTestId(button)).not.toHaveClass('bg-primary')
    expect(step.queryByText('Connected')).toBeNull()
    expect(step.queryByText('Installed')).toBeNull()
    await userEvent.click(step.getByTestId(button))
    expect(where()).toHaveTextContent(path)
    expect(currentTrip()).toBeNull()
  })

  it('expands while another step is still open', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }, { id: 'integrations', state: 'todo' }])
    expect((await expand('ai')).getByTestId('get-started-own-key')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-skip-integrations')).toHaveTextContent('Skip for now')
    expect(screen.queryByTestId('get-started-toggle-integrations')).toBeNull()
  })
})
