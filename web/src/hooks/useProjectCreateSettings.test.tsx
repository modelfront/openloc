// useProjectCreateSettings — the New Project page's settings + workflow draft.
//
// Two invariants worth pinning. The step draft lives only in the ref (the
// Workflow card owns it), while the settings editor emits whole SettingsValues
// objects that still carry the workflowSteps it mounted with — so a scalar or
// TM change arriving after a workflow pick must not clobber the steps, and a
// workflow pick must not clobber a TM added before it. And nothing picks a
// workflow or fills in steps for the user.

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { ReactNode } from 'react'
import { useProjectCreateSettings, workflowStepsError, pretranslateRouterError, DEFAULT_SETTINGS } from './useProjectCreateSettings'
import type { WorkflowStep } from '../components/WorkflowStepsEditor'
import { buildProjectCreatePayload, filterProfileIdsPayload } from '../lib/project-create-payload'
import { makeFilterProfile } from '@/test/fixtures/filter-profile'
import { queryKeys } from '../lib/query-keys'

const api = vi.hoisted(() => ({
  listStepDefinitions: vi.fn(),
  listWorkflows: vi.fn(),
  getWorkflow: vi.fn(),
  getTemplate: vi.fn(),
  getProjectSettings: vi.fn(),
  listFilterProfiles: vi.fn(),
}))
vi.mock('../api', () => api)

const translation = { id: 11, name: 'Translation', step_type: 'human', ai_router_id: null, ai_router_name: null, workflow_count: 1 }
const review = { id: 12, name: 'Review', step_type: 'human', ai_router_id: null, ai_router_name: null, workflow_count: 1 }
const libraryStep = (step_definition_id: number, name: string) => ({
  id: 1, workflow_id: 7, step_order: 1, default_assignee: null, step_definition_id, name,
  step_type: 'human', role_required: 'translator', ai_router_id: null, definition_deleted: false, assignee_name: null,
})
const draft = (name: string): WorkflowStep => ({ step_definition_id: 11, name, step_type: 'human' })

function setup(initialEntry = '/projects/new', ready = false) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[initialEntry]}>{children}</MemoryRouter>
    </QueryClientProvider>
  )
  const applyLanguages = vi.fn()
  const applyMetadata = vi.fn()
  return {
    applyLanguages,
    qc,
    ...renderHook(() => useProjectCreateSettings({ ready, applyLanguages, applyMetadata }), { wrapper }),
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  api.listStepDefinitions.mockResolvedValue([translation, review])
  api.listWorkflows.mockResolvedValue([])
  api.listFilterProfiles.mockResolvedValue([])
})

describe('useProjectCreateSettings — draft ownership', () => {
  it('resumes disabled resources without hiding an assigned TM with automatic lookup off', async () => {
    api.getProjectSettings.mockResolvedValue({
      project: { tm_on_upload: false, mt_on_upload: false },
      tm_assignments: [{ id: 1, tm_id: 4, mode: 'read' }],
      term_assignments: [], workflow_steps: [],
    })
    const { result } = setup('/projects/new?draft=5', true)
    await waitFor(() => expect(result.current.settings.disabledResources).toEqual({
      tm: false, mt: true, terminology: true, qa: true,
    }))
  })

  it('a settings change after a workflow pick keeps the picked steps', async () => {
    api.listWorkflows.mockResolvedValue([{ id: 7, name: 'Standard' }])
    api.getWorkflow.mockResolvedValue({ id: 7, name: 'Standard', steps: [libraryStep(11, 'QE')] })
    const { result } = setup()
    await waitFor(() => expect(result.current.workflows).toHaveLength(1))
    await act(async () => { await result.current.handleWorkflowChange('7') })
    expect(result.current.currentSettings().workflowSteps.map(x => x.name)).toEqual(['QE'])

    // The editor's payload still carries the steps it mounted with (empty).
    act(() => result.current.handleSettingsChange({ ...DEFAULT_SETTINGS, mtOnUpload: false, workflowSteps: [] }))

    const s = result.current.currentSettings()
    expect(s.mtOnUpload).toBe(false)
    expect(s.workflowSteps.map(x => x.name)).toEqual(['QE'])
  })

  it('a workflow pick after adding a TM keeps the TM assignment', async () => {
    api.getWorkflow.mockResolvedValue({ id: 7, name: 'Standard', steps: [libraryStep(11, 'QE')] })
    const { result } = setup()
    await waitFor(() => expect(result.current.workflows).toEqual([]))

    act(() => result.current.handleSettingsChange({
      ...DEFAULT_SETTINGS,
      tmAssignments: [{ id: 0, tmId: 3, mode: 'read', priority: 0, penaltyPct: 0 }],
    }))
    await act(async () => { await result.current.handleWorkflowChange('7') })

    const s = result.current.currentSettings()
    expect(s.tmAssignments).toHaveLength(1)
    expect(s.workflowSteps.map(x => x.name)).toEqual(['QE'])
  })
})

describe('useProjectCreateSettings — seeding', () => {
  it('leaves the workflow unpicked when the org has library workflows', async () => {
    api.listWorkflows.mockResolvedValue([{ id: 7, name: 'Standard' }, { id: 8, name: 'Other' }])
    api.getWorkflow.mockResolvedValue({ id: 8, name: 'Other', steps: [libraryStep(12, 'Review')] })
    const { result, rerender } = setup()

    await waitFor(() => expect(result.current.workflows).toHaveLength(2))
    await act(async () => { await Promise.resolve() })
    expect(result.current.workflowId).toBe('')
    expect(result.current.settings.workflowSteps).toEqual([])
    expect(workflowStepsError(result.current.settings.workflowSteps, result.current.workflowId)).toBe('Pick a workflow, or create one')
    expect(api.getWorkflow).not.toHaveBeenCalled()

    // The user's pick stands across a re-render.
    await act(async () => { await result.current.handleWorkflowChange('8') })
    rerender()
    expect(result.current.workflowId).toBe('8')
    expect(result.current.settings.workflowSteps.map(s => s.name)).toEqual(['Review'])
    expect(api.getWorkflow).toHaveBeenCalledTimes(1)
  })

  it('adds no steps of its own when the org has no library workflows', async () => {
    const { result } = setup()
    await waitFor(() => expect(result.current.workflows).toEqual([]))
    await act(async () => { await Promise.resolve() })
    expect(result.current.settings.workflowSteps).toEqual([])
    expect(result.current.workflowId).toBe('')
    expect(workflowStepsError(result.current.settings.workflowSteps, result.current.workflowId)).toBe('Pick a workflow, or create one')
  })

  it('leaves a Duplicate deep link alone', async () => {
    api.listWorkflows.mockResolvedValue([{ id: 7, name: 'Standard' }])
    const { result } = setup('/projects/new?fromTemplate=5')
    // Both libraries have loaded (the seed effect has had its chance)…
    await waitFor(() => expect(result.current.workflows).toHaveLength(1))
    await act(async () => { await Promise.resolve() })
    // …yet nothing was seeded: the prefill owns the steps.
    expect(api.getWorkflow).not.toHaveBeenCalled()
    expect(result.current.workflowId).toBe('')
    expect(result.current.settings.workflowSteps).toEqual([])
  })
})

describe('useProjectCreateSettings — start from', () => {
  const templateDetail = {
    template: { id: 5, name: 'Marketing', fuzzy_threshold: 0.6, mt_on_upload: false, tm_on_upload: true, workflow_id: null, project_name: 'Ads project', source_language: 'de', target_languages: ['en', 'it'], customer_id: 4 },
    tm_assignments: [], mt_assignments: [], term_assignments: [], workflow_steps: [], tm_profile: null,
  }
  const projectSettings = {
    project: { id: 3, name: 'Source project', customer_id: 9, source_language: 'en', target_languages: ['fr'], fuzzy_threshold: 0.65, mt_on_upload: true, tm_on_upload: true, workflow_id: null },
    tm_assignments: [], mt_assignments: [], term_assignments: [], workflow_steps: [],
  }

  it('From scratch after a template prefill restores the defaults and leaves the workflow unpicked', async () => {
    api.listWorkflows.mockResolvedValue([{ id: 7, name: 'Standard' }])
    api.getWorkflow.mockResolvedValue({ id: 7, name: 'Standard', steps: [libraryStep(11, 'Translation')] })
    api.getTemplate.mockResolvedValue(templateDetail)
    const { result } = setup()
    await waitFor(() => expect(result.current.workflows).toHaveLength(1))
    await act(async () => { await result.current.handleWorkflowChange('7') })
    expect(result.current.workflowId).toBe('7')

    await act(async () => { await result.current.handleTemplateChange('5') })
    expect(result.current.templateId).toBe('5')
    expect(result.current.currentSettings().fuzzyThreshold).toBe(0.6)
    // The template has no library workflow, so the link is gone…
    expect(result.current.workflowId).toBe('')

    await act(async () => { await result.current.resetToDefaults() })
    expect(result.current.templateId).toBe('')
    expect(result.current.hasStartFromDeepLink).toBe(false)
    expect(result.current.currentSettings().fuzzyThreshold).toBe(DEFAULT_SETTINGS.fuzzyThreshold)
    // …and From scratch leaves it unpicked, like a fresh page.
    expect(result.current.workflowId).toBe('')
    expect(result.current.currentSettings().workflowSteps).toEqual([])
    expect(api.getWorkflow).toHaveBeenCalledTimes(1)
  })

  it('a ?fromProject deep link names the source project; a template pick replaces it', async () => {
    api.getProjectSettings.mockResolvedValue(projectSettings)
    api.getTemplate.mockResolvedValue(templateDetail)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects/new?fromProject=3']}>{children}</MemoryRouter>
      </QueryClientProvider>
    )
    const applyLanguages = vi.fn()
    const applyMetadata = vi.fn()
    const { result } = renderHook(() => useProjectCreateSettings({ ready: true, applyLanguages, applyMetadata }), { wrapper })

    expect(result.current.hasStartFromDeepLink).toBe(true)
    await waitFor(() => expect(result.current.fromProjectName).toBe('Source project'))
    expect(result.current.fromProjectId).toBe('3')
    expect(applyLanguages).toHaveBeenCalledWith('en', ['fr'])
    expect(applyMetadata).toHaveBeenCalledWith({ name: 'Source project', customerId: 9 })
    expect(result.current.currentSettings().fuzzyThreshold).toBe(0.65)

    await act(async () => { await result.current.handleTemplateChange('5') })
    expect(result.current.fromProjectId).toBe('')
    expect(result.current.fromProjectName).toBe('')
    expect(result.current.templateId).toBe('5')
    // The template brings its project name and customer, and its own
    // languages take precedence over anything derived from assignments.
    expect(applyMetadata).toHaveBeenLastCalledWith({ name: 'Ads project', customerId: 4 })
    expect(applyLanguages).toHaveBeenLastCalledWith('de', ['en', 'it'])
  })

  // The form has no control for the languages a step runs for, so a copied
  // project starts with every step running for all of them.
  it('a ?fromProject deep link copies the steps without the languages they run for', async () => {
    api.getProjectSettings.mockResolvedValue({
      ...projectSettings,
      project: { ...projectSettings.project, target_languages: ['de', 'fr'] },
      workflow_steps: [
        { id: 1, name: 'Translation', step_type: 'human', step_definition_id: 11, language_scope: 'all', scope_languages: [] },
        { id: 2, name: 'Extra review', step_type: 'human', step_definition_id: 12, language_scope: 'only', scope_languages: ['fr'] },
      ],
    })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects/new?fromProject=3']}>{children}</MemoryRouter>
      </QueryClientProvider>
    )
    const { result } = renderHook(() => useProjectCreateSettings({ ready: true, applyLanguages: vi.fn(), applyMetadata: vi.fn() }), { wrapper })

    await waitFor(() => expect(result.current.fromProjectName).toBe('Source project'))
    const steps = result.current.currentSettings().workflowSteps
    expect(steps.map(s => s.name)).toEqual(['Translation', 'Extra review'])
    expect(steps.map(s => s.language_scope ?? 'all')).toEqual(['all', 'all'])
    expect(steps.map(s => s.scope_languages ?? [])).toEqual([[], []])
  })
})

describe('workflowStepsError', () => {
  it('requires a step or a linked workflow', () => {
    expect(workflowStepsError([], '')).toMatch(/pick a workflow/i)
    expect(workflowStepsError([], '7')).toBeNull()
    expect(workflowStepsError([draft('Translation')], '')).toBeNull()
  })

  it('names the unpicked rows', () => {
    const unpicked: WorkflowStep = { step_definition_id: null, name: '', step_type: 'human' }
    expect(workflowStepsError([draft('Translation'), unpicked, unpicked], '')).toBe('Pick a step for workflow row 2, 3 or remove it')
  })
})

// A template's match scoring must survive the wizard. The wizard always sends
// its own `settings` block next to `template_id`, and the server lets those
// values win, so a scoring field dropped by the prefill silently reverts the
// template's choice to the default.
describe('useProjectCreateSettings — template prefill carries match scoring', () => {
  it('a By TM order template with custom penalties reaches the create payload', async () => {
    api.getTemplate.mockResolvedValue({
      template: {
        id: 5, name: 'Ordered', fuzzy_threshold: 0.8, mt_on_upload: false, tm_on_upload: true,
        sublanguage_penalty_pct: 7, near_exact_penalty_pct: 3, reverse_penalty_pct: 15, tm_lookup_order: 'tm_order',
        source_language: 'en', target_languages: ['fr'],
      },
      tm_assignments: [], term_assignments: [], workflow_steps: [], tm_profile: null,
    })
    const { result } = setup()

    await act(async () => { await result.current.handleTemplateChange('5') })

    await waitFor(() => expect(result.current.currentSettings().tmLookupOrder).toBe('tm_order'))
    const payload = buildProjectCreatePayload({
      name: 'P', sourceLanguage: 'en', targetLanguages: ['fr'], customerId: null,
      deadline: null, templateId: '5', workflowId: '',
    }, result.current.currentSettings())
    expect(payload.template_id).toBe(5)
    expect(payload.settings).toMatchObject({
      tm_lookup_order: 'tm_order', sublanguage_penalty_pct: 7, near_exact_penalty_pct: 3, reverse_penalty_pct: 15, fuzzy_threshold: 0.8,
    })
  })
})

describe('pretranslateRouterError', () => {
  const pre: WorkflowStep = { step_definition_id: 9, name: 'Pre-translation', step_type: 'pretranslate' }

  it('asks for an MT router when Pre-translation has none', () => {
    expect(pretranslateRouterError({ ...DEFAULT_SETTINGS, workflowSteps: [pre], mtRouterId: null }))
      .toBe('Choose an MT router: the Pre-translation workflow fills files in with machine translation.')
  })

  it('passes with a router, or with any other workflow', () => {
    expect(pretranslateRouterError({ ...DEFAULT_SETTINGS, workflowSteps: [pre], mtRouterId: 3 })).toBeNull()
    expect(pretranslateRouterError({ ...DEFAULT_SETTINGS, workflowSteps: [draft('Translation')], mtRouterId: null })).toBeNull()
  })
})

describe('useProjectCreateSettings — requireWorkflow', () => {
  it('optional: no workflow and no steps pass; a half-filled step row is still refused', async () => {
    const { result } = setup()
    await waitFor(() => expect(result.current.workflows).toEqual([]))

    let ok = false
    act(() => { ok = result.current.requireWorkflow({ optional: true }) })
    expect(ok).toBe(true)
    act(() => { ok = result.current.requireWorkflow() })
    expect(ok).toBe(false)

    act(() => result.current.setWorkflowSteps([{ step_definition_id: null, name: '', step_type: 'human' } as unknown as WorkflowStep]))
    act(() => { ok = result.current.requireWorkflow({ optional: true }) })
    expect(ok).toBe(false)
  })
})

// Without a template a new project or template starts from the org's
// default filter profiles. The form sends every format (null for the
// built-in Default), so a form that skipped them would override the default.
describe('useProjectCreateSettings — org default filter profiles', () => {
  const orgDefault = makeFilterProfile(42, 'json_i18n', 'Plain JSON', undefined, { org_default: true })
  const templateDetail = {
    template: { id: 5, name: 'Excel only', fuzzy_threshold: 0.75, mt_on_upload: true, tm_on_upload: true, workflow_id: null,
      filter_profiles: [{ format: 'xlsx', id: 7, name: 'Sheet' }] },
    tm_assignments: [], mt_assignments: [], term_assignments: [], workflow_steps: [], tm_profile: null,
  }

  it('a new form starts from the org defaults and sends them', async () => {
    api.listFilterProfiles.mockResolvedValue([makeFilterProfile(1, 'json_i18n', 'Default', 'builtin:json_i18n-default@1'), orgDefault])
    const { result } = setup()
    await waitFor(() => expect(result.current.settings.filterProfileIds).toEqual({ json_i18n: 42 }))
    expect(filterProfileIdsPayload(result.current.currentSettings().filterProfileIds)).toMatchObject({ json_i18n: 42, xlsx: null })
  })

  it('a template replaces them, and From scratch brings them back', async () => {
    api.listFilterProfiles.mockResolvedValue([orgDefault])
    api.getTemplate.mockResolvedValue(templateDetail)
    const { result } = setup()
    await waitFor(() => expect(result.current.settings.filterProfileIds).toEqual({ json_i18n: 42 }))

    await act(async () => { await result.current.handleTemplateChange('5') })
    expect(result.current.currentSettings().filterProfileIds).toEqual({ xlsx: 7 })

    await act(async () => { await result.current.resetToDefaults() })
    expect(result.current.currentSettings().filterProfileIds).toEqual({ json_i18n: 42 })
  })

  it('a list that fails, then loads on retry, still seeds the defaults', async () => {
    api.listFilterProfiles.mockRejectedValueOnce(new Error('offline')).mockResolvedValue([orgDefault])
    const { result, qc } = setup()
    await waitFor(() => expect(qc.getQueryState(queryKeys.filterProfiles.list())?.status).toBe('error'))
    await act(async () => { await qc.refetchQueries({ queryKey: queryKeys.filterProfiles.list() }) })
    await waitFor(() => expect(result.current.settings.filterProfileIds).toEqual({ json_i18n: 42 }))
  })

  it('a prefill that lands before the profiles keeps its picks', async () => {
    let resolveProfiles: (v: unknown) => void = () => {}
    api.listFilterProfiles.mockReturnValue(new Promise(r => { resolveProfiles = r }))
    api.getTemplate.mockResolvedValue(templateDetail)
    const { result, qc } = setup()
    await act(async () => { await result.current.handleTemplateChange('5') })
    await act(async () => { resolveProfiles([orgDefault]) })
    // The profiles reached the hook, and its effect has run.
    await waitFor(() => expect(qc.getQueryState(queryKeys.filterProfiles.list())?.status).toBe('success'))
    await act(async () => {})
    expect(result.current.currentSettings().filterProfileIds).toEqual({ xlsx: 7 })
  })
})
