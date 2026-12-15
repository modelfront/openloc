// The Edit steps screen set to one target language ("Edit steps for").
//
// Pinned:
//   - The language picked in the read view is the editor's, and back, also
//     when every step runs for all languages.
//   - The choice shows only with more than one target language.
//   - A row the save refuses is named on all steps, by the number shown.
//   - One language lists only the steps its jobs get, numbered in its own
//     order, each saying which other languages run it.
//   - Remove takes a step off that language alone; a step that runs for it
//     alone goes away; a locked one that would go away cannot be removed.
//   - A step the language skips can be turned on for it, in its place.
//   - A step added there runs for that language only.
//   - A date set there is the language's own; the step's date is untouched.
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup, act, fireEvent } from '@testing-library/react'
import { toast } from 'sonner'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { StepDefinitionRow, WorkflowPreview } from '../../api'
import type { WorkflowStep } from '../WorkflowStepsEditor'
import { ProjectWorkflowSteps } from './ProjectWorkflowSteps'
import { stepLanguageScope } from '@/lib/workflow-steps'
import { pickDeadline, PICKER_FLOW_TIMEOUT } from '@/test/deadline-picker'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

afterEach(() => { cleanup(); vi.clearAllMocks() })

const def = (id: number, name: string): StepDefinitionRow => ({
  id, tenant_id: 1, name, step_type: 'human', role_required: 'linguist', ai_router_id: undefined,
  created_at: '2026-01-01', updated_at: '2026-01-01', deleted_at: '', ai_router_name: null, workflow_count: 0, scope: {},
})

const targets = ['es', 'fr', 'de']
const saved: WorkflowStep[] = [
  { id: 1, step_definition_id: 1, name: 'Translation', step_type: 'human', deadline: '2030-12-17T16:00:00Z', language_deadlines: { de: '2030-12-14T09:00:00Z' } },
  { id: 2, step_definition_id: 2, name: 'Review', step_type: 'human', deadline: null, language_scope: 'except', scope_languages: ['fr'] },
  { id: 3, step_definition_id: 3, name: 'Legal review', step_type: 'human', deadline: null, language_scope: 'only', scope_languages: ['de'] },
  { id: 4, step_definition_id: 4, name: 'Final check', step_type: 'human', deadline: null },
]
const preview: WorkflowPreview = { added: 0, removed: 0, changed: 0, open_jobs: 0, start_now: [], effects: [] }

function setup({ steps = saved, targetLangs = targets, refuse }: { steps?: WorkflowStep[]; targetLangs?: string[]; refuse?: string } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['step-definitions'], [def(1, 'Translation'), def(2, 'Review'), def(3, 'Legal review'), def(4, 'Final check'), def(5, 'Proofread')])
  qc.setQueryData(['members'], [])
  for (const t of targetLangs) qc.setQueryData(['users-by-pair', 'en', t], [])
  qc.setQueryData(['languages'], [])
  qc.setQueryData(['ai-routers'], [])
  const onPreview = vi.fn<(steps: WorkflowStep[]) => Promise<WorkflowPreview>>(() =>
    refuse ? Promise.reject(new Error(refuse)) : Promise.resolve(preview))
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <ProjectWorkflowSteps steps={steps} sourceLang="en" targetLangs={targetLangs} onSave={() => Promise.resolve()} onPreview={onPreview} onRefresh={() => {}} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { onPreview }
}

const click = (testId: string) => act(() => { fireEvent.click(screen.getByTestId(testId)) })
const pick = (testId: string, value: string) => act(() => { fireEvent.change(screen.getByTestId(testId), { target: { value } }) })
const editFor = (language: string) => { click('workflow-steps-edit'); click(`workflow-edit-language-${language}`) }
const rowsShown = () => screen.queryAllByTestId(/^workflow-step-row-\d+$/).map(el => el.dataset.testid)
const numberOf = (index: number) => screen.getByTestId(`workflow-step-number-${index}`).textContent
async function save(onPreview: ReturnType<typeof setup>['onPreview']) {
  await act(async () => { fireEvent.click(screen.getByTestId('workflow-steps-save')) })
  expect(onPreview).toHaveBeenCalledTimes(1)
  return onPreview.mock.calls[0][0]
}
const scopes = (steps: WorkflowStep[]) => steps.map(s => [s.name, ...Object.values(stepLanguageScope(s))])

describe('Edit steps for one language', () => {
  it('keeps the picked language between the read view and the editor', async () => {
    setup()
    click('workflow-language-view-fr')
    click('workflow-steps-edit')
    expect(screen.getByTestId('workflow-edit-language-fr')).toHaveAttribute('aria-checked', 'true')
    expect(rowsShown()).toEqual(['workflow-step-row-0', 'workflow-step-row-3'])

    click('workflow-edit-language-de')
    click('workflow-steps-discard')
    expect(screen.getByTestId('workflow-language-view-de')).toHaveAttribute('aria-checked', 'true')
  })

  it('keeps the picked language when every step runs for all languages', () => {
    setup({ steps: saved.map(s => ({ ...s, language_scope: 'all', scope_languages: [] })) })
    expect(screen.getByTestId('workflow-language-view-all')).toHaveAttribute('aria-checked', 'true')
    click('workflow-steps-edit')
    click('workflow-edit-language-es')
    click('workflow-steps-discard')
    expect(screen.getByTestId('workflow-language-view-es')).toHaveAttribute('aria-checked', 'true')
  })

  it('keeps the picked language between the two pickers with seven languages', () => {
    setup({ targetLangs: ['es', 'fr', 'de', 'it', 'ja', 'ko', 'pt-br'] })
    const pick = (testId: string, value: string) =>
      fireEvent.change(screen.getByTestId(testId), { target: { value } })
    pick('workflow-language-view', 'de')
    click('workflow-steps-edit')
    expect(screen.getByTestId('workflow-edit-language')).toHaveValue('de')
    pick('workflow-edit-language', 'ja')
    click('workflow-steps-discard')
    expect(screen.getByTestId('workflow-language-view')).toHaveValue('ja')
  })

  it('names an unfinished row by the number shown, on all steps', async () => {
    const { onPreview } = setup()
    editFor('fr')
    click('workflow-add-step')
    expect(numberOf(4)).toBe('3.')
    await act(async () => { fireEvent.click(screen.getByTestId('workflow-steps-save')) })
    expect(onPreview).not.toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledWith('Pick a step for row 5 or remove it')
    expect(screen.getByTestId('workflow-edit-language-all')).toHaveAttribute('aria-checked', 'true')
    expect(numberOf(4)).toBe('5.')
  })

  it('shows all steps when the server refuses the save, since its step numbers count every step', async () => {
    setup({ refuse: 'step 4 ("Final check") has already been reached' })
    editFor('fr')
    click('workflow-step-remove-3')
    await act(async () => { fireEvent.click(screen.getByTestId('workflow-steps-save')) })
    expect(toast.error).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('workflow-edit-language-all')).toHaveAttribute('aria-checked', 'true')
  })

  it('offers the choice only with more than one target language', () => {
    setup({ targetLangs: ['de'] })
    click('workflow-steps-edit')
    expect(screen.queryByTestId('workflow-edit-language')).not.toBeInTheDocument()
  })

  it('lists only the steps the language gets, in its own numbering, and who else gets them', () => {
    setup()
    editFor('fr')
    expect(rowsShown()).toEqual(['workflow-step-row-0', 'workflow-step-row-3'])
    expect(numberOf(3)).toBe('2.')
    expect(screen.getByTestId('workflow-step-other-languages-0')).toHaveTextContent('All languages')
    expect(screen.getByTestId('workflow-step-other-languages-3')).toHaveTextContent('All languages')

    click('workflow-edit-language-de')
    expect(rowsShown()).toEqual(['workflow-step-row-0', 'workflow-step-row-1', 'workflow-step-row-2', 'workflow-step-row-3'])
    expect(screen.getByTestId('workflow-step-other-languages-1')).toHaveTextContent(/^also es$/i)
    expect(screen.getByTestId('workflow-step-other-languages-2')).toHaveTextContent(/^only de$/i)

    click('workflow-edit-language-all')
    expect(screen.getByTestId('workflow-step-languages-1')).toBeInTheDocument()
    expect(numberOf(3)).toBe('4.')
  })

  it('takes a step off one language, turns on one it skips, and saves both', async () => {
    const { onPreview } = setup()
    editFor('fr')
    click('workflow-step-remove-3')
    expect(rowsShown()).toEqual(['workflow-step-row-0'])
    click('workflow-language-add-1')
    expect(rowsShown()).toEqual(['workflow-step-row-0', 'workflow-step-row-1'])
    expect(numberOf(1)).toBe('2.')

    expect(scopes(await save(onPreview))).toEqual([
      ['Translation', 'all', []],
      ['Review', 'all', []],
      ['Legal review', 'only', ['de']],
      ['Final check', 'except', ['fr']],
    ])
  })

  it('removes a step that runs for that language alone', async () => {
    const { onPreview } = setup()
    editFor('de')
    click('workflow-step-remove-2')
    expect((await save(onPreview)).map(s => s.name)).toEqual(['Translation', 'Review', 'Final check'])
  })

  it('keeps a locked step that would go away, and lets one that stays be taken off', () => {
    setup({ steps: saved.map(s => ({ ...s, locked: true, reached_jobs: 1 })) })
    editFor('de')
    expect(screen.queryByTestId('workflow-step-remove-2')).not.toBeInTheDocument()
    expect(screen.getByTestId('workflow-step-remove-1')).toBeInTheDocument()
  })

  it('adds a new step for that language only', async () => {
    const { onPreview } = setup()
    editFor('es')
    expect(screen.getByTestId('workflow-add-step')).toHaveTextContent('Add step for ES')
    click('workflow-add-step')
    pick('workflow-step-picker-4', '5')
    expect(rowsShown()).toContain('workflow-step-row-4')
    expect(scopes(await save(onPreview)).at(-1)).toEqual(['Proofread', 'only', ['es']])
  })

  it('sets a date for that language alone and shows a language\'s own date', async () => {
    const { onPreview } = setup()
    editFor('de')
    expect(screen.getByTestId('workflow-deadline-own-0')).toHaveTextContent(/de/i)
    click('workflow-edit-language-es')
    expect(screen.queryByTestId('workflow-deadline-own-0')).not.toBeInTheDocument()
    pickDeadline('workflow-deadline-input-3', '2030-12-20', '17:00')
    expect(screen.getByTestId('workflow-deadline-own-3')).toBeInTheDocument()

    const sent = await save(onPreview)
    expect(sent[3].deadline).toBeNull()
    expect(Object.keys(sent[3].language_deadlines ?? {})).toEqual(['es'])
    expect(sent[0].language_deadlines).toEqual({ de: '2030-12-14T09:00:00Z' })
  }, PICKER_FLOW_TIMEOUT)
})
