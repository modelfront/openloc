// StepDefinitionDialog: pins the type ↔ AI-router pairing.
import { describe, it, expect, vi, afterEach } from 'vitest'
import type { ComboboxProps } from '@/components/ui/combobox'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { StepDefinitionDialog } from './StepDefinitionDialog'
import { waitUntilEnabled } from '@/test/wait-until-enabled'
import type { AIRouter } from '../../api'

vi.mock('@/components/ui/combobox', () => ({
  Combobox: ({ value, onChange, options, disabled, 'data-testid': testId, 'aria-invalid': invalid }: ComboboxProps) => (
    <select data-testid={testId} disabled={disabled} aria-invalid={invalid || undefined} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">—</option>
      {options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
    </select>
  ),
}))

afterEach(cleanup)

// A new AI or hybrid step leaves out what a person or the TM already settled.
const AI_DEFAULT = { exclude_types: ['human'] }

const base = { tenant_id: 1, created_at: '', updated_at: '', deleted_at: '' }
const llmRouter: AIRouter = { ...base, id: 20, name: 'LLM router', default_engine_id: 10, unusable: '', rules: [] }
const ruleRouter: AIRouter = { ...base, id: 21, name: 'Rule router', default_engine_id: 10, unusable: '', rules: [{ id: 1, target_lang: 'fr', engine_id: 13 }] }

function setup(onSubmit = vi.fn().mockResolvedValue(undefined)) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['ai-routers'], [llmRouter, ruleRouter])
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <StepDefinitionDialog open onClose={() => {}} onSubmit={onSubmit} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return onSubmit
}

// Re-query each time: the button is remounted when its disabled reason comes or goes.
const submit = () => screen.getByTestId('step-definition-submit')

describe('StepDefinitionDialog', () => {
  it('a human step needs only a name and submits without a router', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    // The AI fields stay in place, greyed out, so the dialog keeps its height.
    expect(screen.getByTestId('step-definition-router')).toBeDisabled()
    expect(screen.getByTestId('step-definition-confirmed')).toBeDisabled()
    expect(screen.getAllByText('Only for steps that run AI.')).toHaveLength(2)
    await user.type(screen.getByTestId('step-definition-name'), 'Proofread')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(onSubmit).toHaveBeenCalledWith({ name: 'Proofread', step_type: 'human', ai_router_id: null, scope: {} })
  })

  it('hybrid / ai steps require an AI router', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    await user.type(screen.getByTestId('step-definition-name'), 'Auto APE')
    await user.click(screen.getByTestId('step-type-option-ai'))
    const router = screen.getByTestId('step-definition-router') as HTMLSelectElement
    const labels = Array.from(router.options).map(o => o.textContent)
    expect(labels).toContain('LLM router')
    expect(labels).toContain('Rule router')
    // Without a router the step cannot be saved, so Create is disabled.
    await waitFor(() => expect(submit()).toHaveAttribute('aria-disabled', 'true'))
    await user.click(submit())
    expect(onSubmit).not.toHaveBeenCalled()
    await user.selectOptions(router, '20')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(onSubmit).toHaveBeenCalledWith({ name: 'Auto APE', step_type: 'ai', ai_router_id: 20, scope: AI_DEFAULT })
  })

  it('sends the scope ticked in the table, and resets what goes to the AI when the type changes', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    await user.type(screen.getByTestId('step-definition-name'), 'Check')
    // A human step: nothing goes to the AI, so In scope is empty and greyed out.
    expect(screen.getByTestId('step-definition-scope-scope-mt')).toBeDisabled()
    expect(screen.getByTestId('step-definition-scope-scope-mt')).not.toBeChecked()
    await user.click(screen.getByTestId('step-type-option-hybrid'))
    expect(screen.getByTestId('step-definition-scope-scope-human')).not.toBeChecked()
    expect(screen.getByTestId('step-definition-scope-scope-mt')).toBeChecked()
    await user.click(screen.getByTestId('step-definition-scope-approve-ice'))
    await user.click(screen.getByTestId('step-definition-scope-scope-mt'))
    expect(screen.getByTestId('step-definition-scope-scope-mt')).not.toBeChecked()
    // Back to human: the exclusions go, the approval stays.
    await user.click(screen.getByTestId('step-type-option-human'))
    expect(screen.getByTestId('step-definition-scope-scope-mt')).toBeDisabled()
    expect(screen.getByTestId('step-definition-scope-scope-mt')).not.toBeChecked()
    expect(screen.getByTestId('step-definition-scope-approve-ice')).toBeChecked()
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(onSubmit).toHaveBeenCalledWith({ name: 'Check', step_type: 'human', ai_router_id: null, scope: { approve_types: ['ice'] } })
  })

  it('sends the approved-segments choice of an AI step, and drops it for a human step', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    await user.type(screen.getByTestId('step-definition-name'), 'Term check')
    // A human step sends nothing to the AI: the choice is greyed out at Skip.
    const picker = () => screen.getByTestId('step-definition-confirmed') as HTMLSelectElement
    expect(picker()).toBeDisabled()
    expect(picker().value).toBe('skip')
    await user.click(screen.getByTestId('step-type-option-ai'))
    expect(picker()).toBeEnabled()
    expect(Array.from(picker().options).slice(1).map(o => o.textContent)).toEqual(['Skip', 'Score and comment', 'Allow rewrite'])
    expect(screen.getByText('Not sent to the AI.')).toBeInTheDocument()
    await user.selectOptions(picker(), 'score')
    expect(screen.getByText('The AI scores and comments them. Text and status never change.')).toBeInTheDocument()
    await user.selectOptions(screen.getByTestId('step-definition-router'), '20')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(onSubmit).toHaveBeenLastCalledWith({ name: 'Term check', step_type: 'ai', ai_router_id: 20, scope: { ...AI_DEFAULT, confirmed: 'score' } })
    // Back to human: the choice goes with the AI.
    await user.click(screen.getByTestId('step-type-option-human'))
    expect(picker()).toBeDisabled()
    expect(picker().value).toBe('skip')
    await user.click(submit())
    expect(onSubmit).toHaveBeenLastCalledWith({ name: 'Term check', step_type: 'human', ai_router_id: null, scope: {} })
  })

  it('opens an existing step with its stored scope, and saves a change to it', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn().mockResolvedValue(undefined)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(['ai-routers'], [llmRouter, ruleRouter])
    const initial = {
      id: 6, tenant_id: 1, name: 'Review', step_type: 'human', role_required: 'linguist',
      created_at: '', updated_at: '', deleted_at: '', ai_router_name: null, workflow_count: 0,
      scope: { lock_types: ['ice'] },
    }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <StepDefinitionDialog open onClose={() => {}} onSubmit={onSubmit} initial={initial} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByDisplayValue('Review')
    expect(screen.getByTestId('step-definition-scope-lock-ice')).toBeChecked()
    await user.click(screen.getByTestId('step-definition-scope-lock-exact_tm'))
    const update = () => screen.getByRole('button', { name: /^update$/i })
    await waitFor(() => expect(update()).not.toHaveAttribute('aria-disabled'))
    await user.click(update())
    expect(onSubmit).toHaveBeenCalledWith({ name: 'Review', step_type: 'human', ai_router_id: null, scope: { lock_types: ['exact_tm', 'ice'] } })
  })

  // A step name is free text whatever router backs it.
  it('saves any step name with any router', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    await user.type(screen.getByTestId('step-definition-name'), 'Proofread')
    await user.click(screen.getByTestId('step-type-option-hybrid'))
    await user.selectOptions(screen.getByTestId('step-definition-router'), '21')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(onSubmit).toHaveBeenCalledWith({ name: 'Proofread', step_type: 'hybrid', ai_router_id: 21, scope: AI_DEFAULT })
  })

  it('keeps Create disabled while the name is empty, says why, and flags the field once left', async () => {
    const user = userEvent.setup()
    const onSubmit = setup()
    await waitFor(() => expect(submit()).toHaveAttribute('aria-disabled', 'true'))
    await user.hover(submit())
    expect(await screen.findByText('Fill in the required fields first.')).toBeInTheDocument()
    await user.click(submit())
    expect(onSubmit).not.toHaveBeenCalled()
    // Whitespace-only still fails the trim; leaving the field shows the error.
    await user.type(screen.getByTestId('step-definition-name'), '   ')
    await user.tab()
    expect(await screen.findByText('Name is required')).toBeInTheDocument()
    expect(submit()).toHaveAttribute('aria-disabled', 'true')
    expect(onSubmit).not.toHaveBeenCalled()
  })

  // Closing mid-save would drop the typed fields if the request then fails.
  it('stays open on Escape and disables Cancel while the save runs', async () => {
    const user = userEvent.setup()
    const onClose = vi.fn()
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(['ai-routers'], [llmRouter, ruleRouter])
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <StepDefinitionDialog open onClose={onClose} onSubmit={() => new Promise<void>(() => {})} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await user.type(screen.getByTestId('step-definition-name'), 'Proofread')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(await screen.findByRole('button', { name: 'Saving…' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
    await user.keyboard('{Escape}')
    expect(onClose).not.toHaveBeenCalled()
  })

  it('surfaces the server rejection inline', async () => {
    const user = userEvent.setup()
    setup(vi.fn().mockRejectedValue(new Error('a step with this name already exists')))
    await user.type(screen.getByTestId('step-definition-name'), 'Review')
    await waitFor(() => expect(submit()).not.toHaveAttribute('aria-disabled'))
    await user.click(submit())
    expect(await screen.findByRole('alert')).toHaveTextContent(/already exists/)
  })
})

describe('StepDefinitionDialog — edit', () => {
  // Anti-tautology RED proof: drop `!isDirty` from the submit's disabled
  // expression → Update is enabled before any change and this fails.
  it('says Update, disabled until something changed', async () => {
    const user = userEvent.setup()
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(['ai-routers'], [llmRouter, ruleRouter])
    const initial = {
      id: 5, tenant_id: 1, name: 'Auto APE', step_type: 'ai', role_required: 'linguist', ai_router_id: 20,
      created_at: '', updated_at: '', deleted_at: '', ai_router_name: 'LLM router', workflow_count: 0, scope: { exclude_types: ['ice', 'exact_tm', 'human'] },
    }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <StepDefinitionDialog open onClose={() => {}} onSubmit={vi.fn().mockResolvedValue(undefined)} initial={initial} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const update = () => screen.getByRole('button', { name: /^update$/i })
    await screen.findByRole('button', { name: /^update$/i })
    // The dialog re-seeds its fields in an effect after opening.
    await screen.findByDisplayValue('Auto APE')
    await waitFor(() => expect(update()).toHaveAttribute('aria-disabled', 'true'))
    await user.hover(update())
    expect(await screen.findByText('Nothing has changed yet.')).toBeInTheDocument()
    await user.type(screen.getByTestId('step-definition-name'), ' v2')
    await waitUntilEnabled(update)
  })

  // Anti-tautology RED proof: drop `aria-invalid={routerStale}` from the
  // router picker → the first assertion fails.
  it('marks the router picker invalid while it points at a deleted router', async () => {
    const user = userEvent.setup()
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(['ai-routers'], [llmRouter, ruleRouter])
    const initial = {
      id: 5, tenant_id: 1, name: 'Auto APE', step_type: 'ai', role_required: 'linguist', ai_router_id: 99,
      created_at: '', updated_at: '', deleted_at: '', ai_router_name: '', workflow_count: 0, scope: { exclude_types: ['ice', 'exact_tm', 'human'] },
    }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <StepDefinitionDialog open onClose={() => {}} onSubmit={vi.fn().mockResolvedValue(undefined)} initial={initial} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const router = await screen.findByTestId('step-definition-router')
    await waitFor(() => expect(router).toHaveAttribute('aria-invalid', 'true'))
    await user.selectOptions(router, '20')
    expect(router).not.toHaveAttribute('aria-invalid')
  })
})
