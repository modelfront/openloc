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
import { currentTrip, endTrip } from '@/lib/get-started'

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function renderCard(steps: GetStartedStep[], over: Partial<GetStartedStatus> = {}) {
  getGetStarted.mockResolvedValue({
    audience: 'admin', hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false, has_project: true, steps, ...over,
  } satisfies GetStartedStatus)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/start']}><GetStartedCard /><Where /></MemoryRouter>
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
  it('starts closed; a click opens it and a second click closes it', async () => {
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

  it('marks the own key as added and still leads to the keys, without a trip', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }])
    const step = await expand('ai')
    expect(within(step.getByTestId('get-started-own-key')).getByText('Added')).toBeInTheDocument()
    expect(step.queryByTestId('get-started-ai-needed')).toBeNull()
    await userEvent.click(step.getByRole('button', { name: 'Manage keys' }))
    expect(where()).toHaveTextContent('/integrations?type=assistant')
    expect(currentTrip()).toBeNull()
  })

  it('marks the trial AI credit as on, and the own key not as added', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }], { trial_ai_credit: true, trial_ai_credit_on: true, trial_ai_credit_cents: 2000 })
    const step = await expand('ai')
    expect(step.getByTestId('get-started-trial')).toHaveTextContent('Use the US$20 trial AI credit')
    expect(within(step.getByTestId('get-started-trial')).getByText('On')).toBeInTheDocument()
    expect(step.queryByTestId('get-started-trial-on')).toBeNull()
    expect(step.queryByText('Added')).toBeNull()
    expect(step.getByRole('button', { name: 'Add a key' })).toBeInTheDocument()
  })

  it('offers the trial AI credit once, closed or expanded, beside an own key', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }], { trial_ai_credit: true })
    expect(await screen.findAllByTestId('get-started-trial-on')).toHaveLength(1)
    const step = await expand('ai')
    expect(step.getAllByTestId('get-started-trial-on')).toHaveLength(1)
  })

  it('the connected MCP step says so and offers nothing more', async () => {
    renderCard([{ id: 'mcp', state: 'done' }], { mcp_connected: true })
    const step = await expand('mcp')
    expect(within(step.getByTestId('get-started-mcp')).getByText('Connected')).toBeInTheDocument()
    expect(within(step.getByTestId('get-started-mcp')).queryByRole('button')).toBeNull()
  })

  it('the connected Store step says so and offers nothing more', async () => {
    renderCard([{ id: 'store', state: 'done' }])
    const step = await expand('store')
    expect(step.getByText('Connected', { selector: 'span' })).toBeInTheDocument()
    expect(step.queryByTestId('get-started-store-connect')).toBeNull()
    expect(step.queryByTestId('get-started-skip-store')).toBeNull()
  })

  it('the done integrations step says Installed and leads to Integrations', async () => {
    renderCard([{ id: 'integrations', state: 'done' }])
    const step = await expand('integrations')
    expect(step.getByText('Installed')).toBeInTheDocument()
    expect(step.queryByTestId('get-started-nothing-to-install')).toBeNull()
    await userEvent.click(step.getByRole('button', { name: 'Open Integrations' }))
    expect(where()).toHaveTextContent(/^\/integrations$/)
  })

  it.each([
    ['store', 'get-started-store-connect', 'get-started-skip-store', '/integrations-store'],
    ['integrations', 'get-started-open-integrations', 'get-started-nothing-to-install', '/integrations'],
    ['mcp', 'get-started-mcp-setup', 'get-started-skip-mcp', '/mcp-settings'],
  ] as const)('a skipped %s step can still be done, with no second skip and no done mark', async (id, button, skip, path) => {
    renderCard([{ id, state: 'skipped' }])
    const step = await expand(id)
    expect(step.queryByTestId(skip)).toBeNull()
    expect(step.queryByText('Connected')).toBeNull()
    expect(step.queryByText('Installed')).toBeNull()
    await userEvent.click(step.getByTestId(button))
    expect(where()).toHaveTextContent(path)
    expect(currentTrip()).toBeNull()
  })

  it('expands while another step is still open', async () => {
    renderCard([{ id: 'ai', state: 'done', detail: 'openai' }, { id: 'integrations', state: 'todo' }])
    expect((await expand('ai')).getByTestId('get-started-own-key')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-nothing-to-install')).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-toggle-integrations')).toBeNull()
  })
})
