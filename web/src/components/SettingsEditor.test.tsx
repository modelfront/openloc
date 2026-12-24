import { describe, it, expect, vi, beforeEach } from 'vitest'
import type { ComponentProps, ReactNode, ReactElement } from 'react'
import type { ComboboxProps } from '@/components/ui/combobox'
import type { AssignmentSection } from './AssignmentSection'
import type { TMAssignmentSection } from './project/TMAssignmentSection'

/** The mocked assignment sections leave the pending create-new promise here. */
type CreateNewWindow = Window & { __lastCreateNewPromise?: ReturnType<NonNullable<ComponentProps<typeof AssignmentSection>['onCreateNewResource']>> }
import { render, screen, within, fireEvent, waitFor, act, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { SettingsEditor, type SettingsValues } from './SettingsEditor'
import { AttentionProvider } from '@/hooks/useAttention'
import { mtRouterPickerHref } from '@/lib/mt-router-picker'
import { makeFilterProfile } from '@/test/fixtures/filter-profile'
import { orgBands } from '@/test/fixtures/analysis'

// Render Combobox as a native <select> in tests so selectOptions() keeps working.
// Pinned actions become sibling buttons (a real <option> would make them look
// selectable, which is exactly what they must not be).
vi.mock('@/components/ui/combobox', () => ({
  Combobox: ({ value, onChange, options, actions, disabled, className, clearable, 'data-testid': testId }: ComboboxProps) => (
    <>
      <select
        data-testid={testId}
        value={value}
        disabled={disabled}
        className={className}
        onChange={(e) => onChange(e.target.value)}
      >
        {/* A picker without a "None" row still needs an option for the empty
            value, or jsdom snaps the select to its first option. */}
        {!options.some(o => o.value === '') && <option value="" hidden />}
        {options.map(o => (
          <option key={o.value} value={o.value} disabled={o.disabled} data-chip={o.chip}>{o.label}</option>
        ))}
      </select>
      {clearable && value !== '' && (
        <button data-testid={testId ? `${testId}-clear` : undefined} onClick={() => onChange('')}>Clear</button>
      )}
      {(actions ?? []).map(a => (
        <button key={a.key} data-testid={testId ? `${testId}-action-${a.key}` : undefined} onClick={a.onSelect}>
          {a.label}
        </button>
      ))}
    </>
  ),
}))

// Mock sonner
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn() },
}))

// Mock AssignmentSection — expose onDraftChange and onCreateNewResource via
// buttons so tests can trigger them. The onCreateNewResource button calls the
// callback and stores the resulting promise on window for tests to await.
vi.mock('./AssignmentSection', () => ({
  resKey: (kind: string | undefined, id: number) => (kind ? `${kind}:${id}` : String(id)),
  parseResKey: (v: string) => {
    const i = v.indexOf(':')
    return i === -1 ? { id: Number(v) } : { kind: v.slice(0, i), id: Number(v.slice(i + 1)) }
  },
  AssignmentSection: ({ title, resources, onDraftChange, onCreateNewResource, headerContent, resourceActions, resourcePath }: Pick<ComponentProps<typeof AssignmentSection>, 'title' | 'resources' | 'onDraftChange' | 'onCreateNewResource' | 'headerContent' | 'resourceActions' | 'resourcePath'>) => (
    <div data-testid={`assignment-section-${title.toLowerCase().replace(/\s/g, '-')}`} data-resource-path={resourcePath?.(3)}>
      {title}
      {headerContent}
      {resources.map(r => r.meta != null && <span key={r.id} data-testid={`resource-meta-${r.id}`}>{r.meta}</span>)}
      {(resourceActions ?? []).map(a => (
        <button key={a.key} data-testid={`row-action-${title.toLowerCase().replace(/\s/g, '-')}-${a.key}`} onClick={a.onSelect}>
          {a.label}
        </button>
      ))}
      {onDraftChange && (
        <button data-testid={`draft-${title.toLowerCase().replace(/\s/g, '-')}`}
          onClick={() => onDraftChange([{ id: 0, resourceId: 1, resourceName: 'Test', sourceLang: 'en', targetLang: 'fr' }])}
        >Add Draft</button>
      )}
      {onCreateNewResource && (
        <button data-testid={`create-new-${title.toLowerCase().replace(/\s/g, '-')}`}
          onClick={() => {
            // Store the pending promise on window so tests can inspect it
            ;(window as CreateNewWindow).__lastCreateNewPromise = onCreateNewResource({ sourceLang: 'en', targetLang: 'fr' })
          }}
        >Create New</button>
      )}
    </div>
  ),
}))

// Mock TMAssignmentSection (per-TM). Mirrors the AssignmentSection mock
// so the existing "renders all sections" / draft / create-new tests still work,
// but emits a per-TM item shape.
vi.mock('./project/TMAssignmentSection', () => ({
  TMAssignmentSection: ({ onDraftChange, onCreateNewResource, footer }: Pick<ComponentProps<typeof TMAssignmentSection>, 'onDraftChange' | 'onCreateNewResource' | 'footer'>) => (
    <div data-testid="assignment-section-translation-memory">
      {footer}
      Translation memory
      {onDraftChange && (
        <button data-testid="draft-translation-memory"
          onClick={() => onDraftChange([{ id: 0, tmId: 1, mode: 'read_write', priority: 0 }])}
        >Add Draft</button>
      )}
      {onDraftChange && (
        <button data-testid="draft-two-translation-memories"
          onClick={() => onDraftChange([
            { id: 0, tmId: 1, mode: 'read_write', priority: 0 },
            { id: 0, tmId: 2, mode: 'read', priority: 1 },
          ])}
        >Add Two</button>
      )}
      {onCreateNewResource && (
        <button data-testid="create-new-translation-memory"
          onClick={() => { (window as CreateNewWindow).__lastCreateNewPromise = onCreateNewResource({ sourceLang: 'en', targetLang: '' }) }}
        >Create New</button>
      )}
    </div>
  ),
}))

// Mock API calls
vi.mock('../api', async () => {
  const { orgBands } = await import('@/test/fixtures/analysis')
  return {
  listTMLanguagePairs: vi.fn().mockResolvedValue([]),
  // The Analysis card shows the organization's bands.
  getOrgSettings: vi.fn().mockResolvedValue({ analysis_bands: orgBands() }),
  getTMProfile: vi.fn().mockResolvedValue({ id: 7, name: 'Acme', usage_count: 0, fuzzy_threshold: 0.5, sublanguage_penalty_pct: 1, near_exact_penalty_pct: 1, reverse_penalty_pct: 5, tm_assignments: [] }),
  createTMProfile: vi.fn().mockResolvedValue({ id: 8 }),
  updateTMProfile: vi.fn().mockResolvedValue({}),
  ApiError: class ApiError extends Error { status: number; constructor(status: number, message: string) { super(message); this.status = status } },
  setTMProfileTMs: vi.fn().mockResolvedValue([]),
  getEngineLanguages: vi.fn().mockResolvedValue([]),
  getTermBase: vi.fn().mockResolvedValue({ term_base: { source_language: 'en', target_language: 'es' }, entry_count: 0 }),
  // The MT pickers decorate AI-as-MT engines with provider/model/mode chips
  // (ai-engine-chips); empty catalogs = no chips, which these tests don't check.
  listAIEngines: vi.fn().mockResolvedValue([]),
  listAIPrompts: vi.fn().mockResolvedValue([]),
  listAIVendors: vi.fn().mockResolvedValue([]),
  // The server's list for a source language: only the profiles that suit it,
  // the one a new project starts with marked suggested.
  listSegmentationProfiles: vi.fn((lang?: string) => Promise.resolve(segmentationProfilesFor(lang))),
  listFilterProfiles: vi.fn(() => Promise.resolve([
    filterProfile(101, 'Default', 'json_i18n', 'builtin:json_i18n-default@1'),
    filterProfile(102, 'Plain text strings', 'json_i18n', 'builtin:json_i18n-plain@1'),
    filterProfile(201, 'Default', 'xlsx', 'builtin:xlsx-default@1'),
    filterProfile(202, 'Product sheet', 'xlsx', undefined, true),
  ])),
  }
})


const filterProfile = (id: number, name: string, format: string, builtinKey?: string, orgDefault = false) =>
  makeFilterProfile(id, format, name, builtinKey, { org_default: orgDefault })

const segProfile = (id: number, name: string, sourceLanguage: string, suggested = false) =>
  ({ id, name, source_languages: sourceLanguage ? [sourceLanguage] : [], suggested, builtin: id < 10, builtin_key: id === 1 ? 'builtin:default@1' : undefined, description: '', definition: { mode: 'sentence', rules: [], abbreviations: [], number_abbreviations: [] }, created_at: '', updated_at: '' })
function segmentationProfilesFor(lang?: string) {
  if (lang === 'is') return [segProfile(1, 'Default', '', true), segProfile(10, 'Icelandic legal', 'is')]
  if (lang === 'de') return [segProfile(1, 'Default', ''), segProfile(2, 'German', 'de', true)]
  return [segProfile(1, 'Default', ''), segProfile(2, 'German', 'de'), segProfile(10, 'Icelandic legal', 'is')]
}

// Mock inline-create dialogs — they use useMutation which needs a QueryClient.
// SettingsEditor tests don't wrap with a QueryClientProvider, so mock the
// dialogs to expose their onCreated/onClose callbacks via test buttons.
vi.mock('./CreateTMDialog', () => ({
  CreateTMDialog: ({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: (id: number) => void }) =>
    open ? (
      <div data-testid="create-tm-dialog">
        Create TM Dialog
        <button data-testid="tm-dialog-created" onClick={() => onCreated(99)}>Fire onCreated</button>
        <button data-testid="tm-dialog-close" onClick={onClose}>Fire onClose</button>
      </div>
    ) : null,
}))
vi.mock('./CreateTermBaseDialog', () => ({
  CreateTermBaseDialog: ({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: (id: number) => void }) =>
    open ? (
      <div data-testid="create-tb-dialog">
        Create term base Dialog
        <button data-testid="tb-dialog-created" onClick={() => onCreated(77)}>Fire onCreated</button>
        <button data-testid="tb-dialog-close" onClick={onClose}>Fire onClose</button>
      </div>
    ) : null,
}))

// Tooltip mock (base-ui needs portal/positioning unavailable in jsdom)
// NOTE: vi.mock factories are hoisted — can't import shared mocks. Keep in sync with test/mocks.ts.
vi.mock('@/components/ui/tooltip', async () => {
  const { cloneElement } = await import('react')
  return {
    Tooltip: ({ children }: { children?: ReactNode }) => children,
    TooltipTrigger: ({ children, render }: { children?: ReactNode; render?: ReactElement }) => render ? cloneElement(render, {}, children) : children,
    TooltipContent: ({ children }: { children?: ReactNode }) => children,
    TooltipProvider: ({ children }: { children?: ReactNode }) => children,
    Hint: ({ children }: { children?: ReactNode }) => children,
  }
})

const baseValues: SettingsValues = {
  fuzzyThreshold: 0.75,
  sublanguagePenaltyPct: 1,
  nearExactPenaltyPct: 1,
  reversePenaltyPct: 5,
  tmLookupOrder: 'match_percent',
  mtOnUpload: false,
  tmOnUpload: false,
  tmSaveAutoApproved: false,
  analysisBands: null,
  autoComplete: true,
  filterProfileIds: {},
  linguistTerms: 'pending',
  qaProfileId: null,
  segmentationProfileId: null,
  tmAssignments: [],
  mtRouterId: null,
  termAssignments: [],
  workflowSteps: [{ step_definition_id: 1, name: 'Translation', step_type: 'human' }],
}

const configured = { ...baseValues, mtRouterId: 1, tmAssignments: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0 }] }

const qaProfiles = [
  { id: 1, name: 'Standard QA' },
  { id: 2, name: 'Strict QA' },
]

// A router whose default engine takes every target language.
const coversAll = { rules: [], default_mt_engine_id: 1 }

function renderEditor(overrides: Partial<Parameters<typeof SettingsEditor>[0]> = {}) {
  const defaults = {
    values: baseValues,
    tmCollections: [{ id: 1, name: 'Default TM' }],
    mtRouters: [{ id: 1, name: 'Default MT router', ...coversAll }],
    termBases: [{ id: 1, name: 'Term base', source_language: 'en', target_languages: ['de'] }],
    qaProfiles,
    mode: 'edit' as const,
    onUpdateScalars: vi.fn().mockResolvedValue(undefined),
    onSaveTMAssignments: vi.fn().mockResolvedValue(undefined),
    onSaveTermAssignments: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  }
  // QueryClient + Router: the MT router picker's "New MT router" entry
  // navigates and invalidates the router caches (useEngineCreateActions).
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return {
    ...render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <SettingsEditor {...defaults} />
        </MemoryRouter>
      </QueryClientProvider>,
    ),
    onUpdateScalars: defaults.onUpdateScalars as ReturnType<typeof vi.fn>,
  }
}

describe('SettingsEditor', () => {
  beforeEach(() => { vi.clearAllMocks() })

  it("create mode: a template's own analysis bands replace the form's when it is picked", async () => {
    const tree = (values: SettingsValues) => (
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <SettingsEditor values={values} tmCollections={[]} mtRouters={[]} termBases={[]} qaProfiles={qaProfiles} mode="create" onChange={vi.fn()} />
        </MemoryRouter>
      </QueryClientProvider>
    )
    const { rerender } = render(tree(baseValues))
    expect(screen.getByTestId('analysis-mode-default')).toBeChecked()
    // The template prefill hands the editor new values.
    rerender(tree({ ...baseValues, analysisBands: orgBands({ fuzzy: [{ min: 90, weight_pct: 30 }, { min: 60, weight_pct: 70 }] }) }))
    await waitFor(() => expect(screen.getByTestId('analysis-mode-default')).not.toBeChecked())
    expect(screen.getByTestId('analysis-bands-start-0')).toHaveValue(90)
    expect(screen.getByTestId('analysis-bands-start-1')).toHaveValue(60)
    expect(screen.getByTestId('analysis-bands-weight-1')).toHaveValue(70)
  })

  it('puts each pre-translation switch in the card it controls', () => {
    renderEditor({ values: configured })
    const tmCard = screen.getByTestId('tm-section')
    const mtCard = screen.getByTestId('mt-section')
    expect(within(tmCard).getByRole('checkbox', { name: /translation memory.*start or upload/i })).toBeInTheDocument()
    expect(within(mtCard).getByRole('checkbox', { name: /machine translation.*start or upload/i })).toBeInTheDocument()
    // Project settings keeps only the project-wide switches.
    const projectCard = screen.getByText('Project settings').closest('div')!
    expect(within(projectCard).queryByRole('checkbox', { name: /start or upload/i })).not.toBeInTheDocument()
    expect(within(projectCard).getByTestId('settings-auto-complete')).toBeInTheDocument()
  })

  // A template has one filter profile picker per format; a format without a
  // pick shows its Default, and picking the Default again goes back to null
  // (no pick). A project has none: it takes the template's or the
  // organization's, and each file gets its own pick when it is uploaded.
  describe('Filter profiles', () => {
    const renderTemplate = (o: Partial<Parameters<typeof SettingsEditor>[0]> = {}) => renderEditor({ entity: 'template', ...o })

    it("a project's settings have no per-format pickers, in edit and create mode", async () => {
      for (const mode of ['edit', 'create'] as const) {
        renderEditor({ mode, values: { ...baseValues, filterProfileIds: { xlsx: 202 } } })
        const section = await screen.findByTestId('file-configurations-section')
        expect(within(section).getByTestId('segmentation-mode')).toBeInTheDocument()
        expect(screen.queryByTestId('filter-profiles-heading')).not.toBeInTheDocument()
        expect(screen.queryByTestId('filter-profiles-toggle')).not.toBeInTheDocument()
        cleanup()
      }
    })

    const jsonPicker = () => screen.getByTestId('filter-profile-select-json_i18n')
    const toggle = () => screen.getByTestId('filter-profiles-toggle')
    // The rows sit behind the "File import settings" toggle, closed at first.
    const openFilters = () => userEvent.click(toggle())

    it('starts closed, with a summary of the formats that have a pick', async () => {
      renderTemplate()
      await waitFor(() => expect(toggle()).toHaveTextContent('All Default'))
      expect(toggle()).toHaveAttribute('aria-expanded', 'false')
      expect(screen.queryByTestId('filter-profile-select-json_i18n')).not.toBeInTheDocument()
      cleanup()
      renderTemplate({ values: { ...baseValues, filterProfileIds: { xlsx: 202, json_i18n: 101 } } })
      // The JSON pick is its Default, so only Excel counts.
      await waitFor(() => expect(toggle()).toHaveTextContent('Excel picked'))
      await openFilters()
      expect(toggle()).toHaveAttribute('aria-expanded', 'true')
      expect(screen.getByTestId('filter-profile-select-xlsx')).toHaveValue('202')
    })

    it('a list that fails to load shows a plain heading and the error, not a toggle that opens nothing', async () => {
      const api = await import('../api')
      vi.mocked(api.listFilterProfiles).mockRejectedValueOnce(new Error('server unavailable'))
      renderTemplate()
      const section = await screen.findByTestId('file-configurations-section')
      await waitFor(() => expect(section).toHaveTextContent("Couldn't load the file configurations: server unavailable"))
      expect(screen.getByTestId('filter-profiles-heading')).toHaveTextContent('File import settings')
      expect(screen.queryByTestId('filter-profiles-toggle')).toBeNull()
      expect(screen.queryByTestId('filter-profile-select-json_i18n')).toBeNull()
      expect(section).not.toHaveTextContent('All Default')
    })

    it('names a built-in "(built-in)", as the segmentation picker does, and chips the org default', async () => {
      renderTemplate()
      await openFilters()
      const xlsxPicker = () => screen.getByTestId('filter-profile-select-xlsx')
      await waitFor(() => expect(xlsxPicker()).toHaveValue('201'))
      const options = [...xlsxPicker().querySelectorAll('option[value]:not([hidden])')]
      expect(options.map(o => o.textContent)).toEqual(['Default (built-in)', 'Product sheet'])
      expect(options.map(o => o.getAttribute('data-chip'))).toEqual([null, 'Org default'])
    })

    it('says under the rows that other file types need no configuration, with a link to the supported formats', async () => {
      renderTemplate()
      expect(screen.queryByTestId('other-file-types-note')).not.toBeInTheDocument()
      await openFilters()
      const note = screen.getByTestId('other-file-types-note')
      expect(note).toHaveTextContent('Other file types, such as Word and PowerPoint, need no configuration.')
      expect(within(note).getByRole('link', { name: /Supported file formats/ })).toHaveAttribute('href', '/docs/reference/file-formats')
    })

    it('shows the Default until a profile is picked, then the pick', async () => {
      renderTemplate()
      await openFilters()
      await waitFor(() => expect(jsonPicker()).toHaveValue('101'))
      cleanup()
      renderTemplate({ values: { ...baseValues, filterProfileIds: { json_i18n: 102 } } })
      await openFilters()
      await waitFor(() => expect(jsonPicker()).toHaveValue('102'))
    })

    it('edit mode: a pick saves that format alone', async () => {
      const { onUpdateScalars } = renderTemplate()
      await openFilters()
      await waitFor(() => expect(jsonPicker()).toHaveValue('101'))
      await userEvent.selectOptions(jsonPicker(), '102')
      expect(onUpdateScalars).toHaveBeenCalledWith({ filter_profile_ids: { json_i18n: 102 } })
    })

    it('edit mode: picking the Default again sends null', async () => {
      const { onUpdateScalars } = renderTemplate({ values: { ...baseValues, filterProfileIds: { json_i18n: 102 } } })
      await openFilters()
      await waitFor(() => expect(jsonPicker()).toHaveValue('102'))
      await userEvent.selectOptions(jsonPicker(), '101')
      expect(onUpdateScalars).toHaveBeenCalledWith({ filter_profile_ids: { json_i18n: null } })
    })

    it('create mode: a pick reaches the draft and keeps the other values', async () => {
      const onChange = vi.fn()
      renderTemplate({ mode: 'create', values: { ...baseValues, autoComplete: false, filterProfileIds: { xlsx: 202 } }, onChange, onUpdateScalars: undefined })
      await openFilters()
      await waitFor(() => expect(jsonPicker()).toHaveValue('101'))
      await userEvent.selectOptions(jsonPicker(), '102')
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ filterProfileIds: { xlsx: 202, json_i18n: 102 }, autoComplete: false }))
    })
  })

  // Linguists can add terms: No, or Yes with the status their terms get.
  describe('Linguists can add terms', () => {
    const picker = () => screen.getByTestId('linguist-terms-select')
    const termBase = (mode: string) => ({ id: 1, resourceId: 1, resourceName: 'Main', sourceLang: 'en', targetLang: 'fr', mode })
    const writable = { ...baseValues, termAssignments: [termBase('read_write')] }

    it('shows the stored value in the Terminology card, not in Project settings', () => {
      renderEditor({ values: { ...writable, linguistTerms: 'off' } })
      const termCard = screen.getByTestId('terminology-settings')
      expect(within(termCard).getByTestId('linguist-terms-select')).toHaveValue('off')
      const projectCard = screen.getByText('Project settings').closest('div')!
      expect(within(projectCard).queryByTestId('linguist-terms-select')).toBeNull()
    })

    it('edit mode: picking approved saves it', async () => {
      const { onUpdateScalars } = renderEditor({ values: writable })
      expect(picker()).toHaveValue('pending')
      await userEvent.selectOptions(picker(), 'approved')
      expect(onUpdateScalars).toHaveBeenCalledWith({ linguist_terms: 'approved' })
    })

    it('create mode: picking off reaches the draft and keeps the other values', async () => {
      const onChange = vi.fn()
      renderEditor({ mode: 'create', values: { ...writable, autoComplete: false }, onChange, onUpdateScalars: undefined })
      await userEvent.selectOptions(picker(), 'off')
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ linguistTerms: 'off', autoComplete: false }))
      expect(picker()).toHaveValue('off')
    })

    it('is disabled, and says why, while no term base allows Write', () => {
      renderEditor({ values: { ...baseValues, termAssignments: [termBase('read')] } })
      expect(picker()).toBeDisabled()
      expect(screen.getByText('Tick Write on a term base to let linguists add terms.')).toBeInTheDocument()
    })

    it('reveals the picker when the first term base is added to the draft', () => {
      renderEditor({ mode: 'create', onChange: vi.fn() })
      expect(screen.queryByTestId('linguist-terms-select')).toBeNull()
      fireEvent.click(screen.getByTestId('terminology-mode-on'))
      fireEvent.click(screen.getByTestId('draft-term-bases'))
      expect(picker()).toBeEnabled()
    })

    it('is enabled once a term base allows Write', () => {
      renderEditor({ values: writable })
      expect(picker()).toBeEnabled()
      expect(screen.queryByText('Tick Write on a term base to let linguists add terms.')).toBeNull()
      expect(screen.getByText("Linguists' terms wait for a project manager to approve them.")).toBeInTheDocument()
    })
  })

  it('renders all sections', () => {
    renderEditor({ values: configured })

    expect(screen.getByText('Project settings')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })).toBeInTheDocument()
    expect(screen.getByRole('spinbutton', { name: /fuzzy match threshold/i })).toBeInTheDocument()
    expect(screen.getByText(/qa profile/i)).toBeInTheDocument()

    expect(screen.getByTestId('assignment-section-translation-memory')).toBeInTheDocument()
    expect(screen.getByTestId('mt-section')).toBeInTheDocument()
    expect(screen.getByTestId('mt-router-select')).toBeInTheDocument()
    expect(screen.getByTestId('assignment-section-term-bases')).toBeInTheDocument()
  })

  it('labels each term base with its concept count', () => {
    renderEditor({
      termBases: [
        { id: 1, name: 'Big', source_language: 'en', target_languages: ['de'], entry_count: 1234 },
        { id: 2, name: 'One', source_language: 'en', target_languages: ['de'], entry_count: 1 },
        { id: 3, name: 'Unknown', source_language: 'en', target_languages: ['de'] },
      ],
    })
    expect(screen.getByTestId('resource-meta-1')).toHaveTextContent(/^1,234 concepts$/)
    expect(screen.getByTestId('resource-meta-2')).toHaveTextContent(/^1 concept$/)
    expect(screen.queryByTestId('resource-meta-3')).not.toBeInTheDocument()
  })

  // The New project page's Workflow card names the MT router before anything
  // is saved, so the editor hands it the values it holds.
  it('gives afterProjectSettings the live MT router and MT-on-upload values', () => {
    renderEditor({
      mode: 'create',
      onChange: vi.fn(),
      values: { ...baseValues, mtRouterId: null, mtOnUpload: true },
      mtRouters: [{ id: 1, name: 'Default MT router', ...coversAll }, { id: 2, name: 'Backup MT router', ...coversAll }],
      afterProjectSettings: ({ mtRouterName, mtOnUpload }) => (
        <span data-testid="live">{mtRouterName ?? 'none'}|{String(mtOnUpload)}</span>
      ),
    })
    expect(screen.getByTestId('live')).toHaveTextContent('none|true')
    fireEvent.change(screen.getByTestId('mt-router-select'), { target: { value: '2' } })
    expect(screen.getByTestId('live')).toHaveTextContent('Backup MT router|true')
  })

  // Pre-translation fills files in with MT, so its MT switch is on and
  // cannot be turned off (the server refuses it too).
  describe('Pre-translation workflow', () => {
    const preValues: SettingsValues = {
      ...baseValues,
      mtOnUpload: false,
      mtRouterId: 1,
      workflowSteps: [{ step_definition_id: 9, name: 'Pre-translation', step_type: 'pretranslate' }],
    }
    const mtSwitch = () => screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })

    it('shows MT on upload on and locked', async () => {
      const { onUpdateScalars } = renderEditor({ values: preValues })
      expect(mtSwitch()).toBeChecked()
      expect(mtSwitch()).toBeDisabled()
      await userEvent.click(mtSwitch())
      expect(onUpdateScalars).not.toHaveBeenCalled()
      expect(screen.getByTestId('settings-mt-locked')).toHaveTextContent('Always on with Raw MT/AI.')
      expect(screen.queryByTestId('settings-mt-router-required')).not.toBeInTheDocument()
    })

    it('asks for an MT router when none is chosen', () => {
      renderEditor({ values: { ...preValues, mtRouterId: null } })
      expect(screen.getByTestId('settings-mt-router-required')).toHaveTextContent('Choose an MT router: the project cannot start without one.')
    })

    it('requires machine translation even if it was turned off before choosing Raw MT/AI', () => {
      renderEditor({ mode: 'create', values: { ...preValues, disabledResources: { mt: true } } })
      expect(screen.getByTestId('mt-mode-on')).toBeChecked()
      expect(screen.getByTestId('mt-mode-off')).toBeDisabled()
      expect(screen.getByTestId('mt-router-select')).toHaveValue('1')
    })

    it('leaves the switch alone for any other workflow', () => {
      renderEditor({ values: configured })
      expect(mtSwitch()).not.toBeChecked()
      expect(mtSwitch()).toBeEnabled()
      expect(screen.queryByTestId('settings-mt-locked')).not.toBeInTheDocument()
    })
  })

  // A new project asks where the TMs and the MT come from before it lets the
  // user switch the pre-translation on or off.
  describe('create mode: the unanswered TM / MT source', () => {
    const tmSwitch = () => screen.getByRole('checkbox', { name: /translation memory.*start or upload/i })
    const mtSwitch = () => screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })

    it('starts with no TM source chosen: no memory list, and the TM switch is hidden', () => {
      renderEditor({ mode: 'create', values: { ...baseValues, tmOnUpload: true }, onChange: vi.fn(), onUpdateScalars: undefined })
      expect(screen.getByTestId('tm-profile-select')).toHaveValue('')
      expect(screen.queryByTestId('assignment-section-translation-memory')).toBeNull()
      expect(screen.queryByTestId('settings-tm-on-upload')).toBeNull()
    })

    it('choosing "From scratch" reveals the list and adding a TM reveals the switch', async () => {
      const user = userEvent.setup()
      const onChange = vi.fn()
      renderEditor({ mode: 'create', values: { ...baseValues, tmOnUpload: true }, onChange, onUpdateScalars: undefined })

      await user.selectOptions(screen.getByTestId('tm-profile-select'), 'custom')

      expect(screen.getByTestId('assignment-section-translation-memory')).toBeInTheDocument()
      expect(screen.queryByTestId('settings-tm-on-upload')).toBeNull()
      await user.click(screen.getByTestId('draft-translation-memory'))
      expect(tmSwitch()).toBeChecked()
      await user.click(tmSwitch())
      expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ tmOnUpload: false }))
    })

    // The wizard never feeds edits back through `values` (it keeps them in a
    // ref), so the lookup order toggle has to track both its own choice and the
    // TM rows being added.
    it('"From scratch": the TM lookup order appears at two TMs, then switches and reaches the draft', async () => {
      const user = userEvent.setup()
      const onChange = vi.fn()
      renderEditor({ mode: 'create', values: { ...baseValues, tmOnUpload: true }, onChange, onUpdateScalars: undefined })
      const orderSelect = () => screen.getByTestId('tm-lookup-order-select')
      const field = () => screen.queryByTestId('tm-lookup-order-field')
      await user.selectOptions(screen.getByTestId('tm-profile-select'), 'custom')
      expect(field()).toBeNull()
      await user.click(screen.getByTestId('draft-translation-memory'))
      expect(field()).toBeNull()
      await user.click(screen.getByTestId('draft-two-translation-memories'))
      expect(orderSelect()).not.toBeDisabled()
      expect(orderSelect()).toHaveValue('match_percent')

      await user.selectOptions(orderSelect(), 'tm_order')
      expect(orderSelect()).toHaveValue('tm_order')
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ tmLookupOrder: 'tm_order' }))

      await user.selectOptions(orderSelect(), 'match_percent')
      expect(orderSelect()).toHaveValue('match_percent')
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ tmLookupOrder: 'match_percent' }))
    })

    it('"From scratch": a reversed TM penalty reaches the draft and keeps the other penalties', async () => {
      const user = userEvent.setup()
      const onChange = vi.fn()
      renderEditor({ mode: 'create', values: { ...baseValues, nearExactPenaltyPct: 3, tmOnUpload: true }, onChange, onUpdateScalars: undefined })
      await user.selectOptions(screen.getByTestId('tm-profile-select'), 'custom')

      fireEvent.change(screen.getByLabelText('Reversed TM penalty'), { target: { value: '8' } })
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ reversePenaltyPct: 8, nearExactPenaltyPct: 3 }))
    })

    it('a prefilled TM list counts as an answer (a template brings its own)', () => {
      renderEditor({
        mode: 'create',
        values: { ...baseValues, tmAssignments: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0 }] },
        onChange: vi.fn(),
        onUpdateScalars: undefined,
      })
      expect(screen.getByTestId('assignment-section-translation-memory')).toBeInTheDocument()
      expect(tmSwitch()).not.toBeDisabled()
    })

    it('the MT switch is hidden until a router is picked', async () => {
      const user = userEvent.setup()
      renderEditor({ mode: 'create', values: { ...baseValues, mtOnUpload: true }, onChange: vi.fn(), onUpdateScalars: undefined })
      expect(screen.queryByTestId('settings-mt-on-upload')).toBeNull()

      await user.selectOptions(screen.getByTestId('mt-router-select'), '1')
      expect(mtSwitch()).toBeChecked()
    })

    it('a saved project always shows its setup, even with nothing assigned', () => {
      renderEditor({ values: baseValues })
      expect(screen.getByTestId('tm-profile-select')).toHaveValue('custom')
      expect(screen.getByTestId('assignment-section-translation-memory')).toBeInTheDocument()
      expect(screen.queryByTestId('settings-tm-on-upload')).toBeNull()
      expect(screen.queryByTestId('settings-mt-on-upload')).toBeNull()
    })
  })

  it('starts with terminology and QA off until explicitly enabled', () => {
    renderEditor({ mode: 'create', values: baseValues, onChange: vi.fn() })
    expect(screen.getByTestId('terminology-mode-off')).toBeChecked()
    expect(screen.getByTestId('qa-mode-off')).toBeChecked()
    expect(screen.queryByTestId('draft-term-bases')).toBeNull()
    expect(screen.queryByTestId('qa-profile-select')).toBeNull()
    fireEvent.click(screen.getByTestId('qa-mode-on'))
    expect(screen.getByTestId('qa-profile-select')).toBeInTheDocument()
  })

  it('hides disabled resources and restores the draft selections when switched back on', () => {
    const onChange = vi.fn()
    renderEditor({ mode: 'create', values: { ...configured, qaProfileId: 1 }, onChange })
    fireEvent.click(screen.getByTestId('terminology-mode-on'))
    fireEvent.click(screen.getByTestId('draft-term-bases'))
    fireEvent.change(screen.getByLabelText('Fuzzy match threshold'), { target: { value: '82' } })
    for (const [resource, field] of [['tm', 'tm-profile-select'], ['mt', 'mt-router-select'], ['terminology', 'linguist-terms-select'], ['qa', 'qa-profile-select']]) {
      fireEvent.click(screen.getByTestId(resource + '-mode-off'))
      expect(screen.queryByTestId(field)).toBeNull()
      expect(onChange.mock.lastCall![0].disabledResources[resource]).toBe(true)
      fireEvent.click(screen.getByTestId(resource + '-mode-on'))
      expect(screen.getByTestId(field)).toBeInTheDocument()
    }
    expect(screen.getByTestId('mt-router-select')).toHaveValue('1')
    expect(screen.getByTestId('qa-profile-select')).toHaveValue('1')
    expect(screen.getByTestId('settings-tm-on-upload')).toBeEnabled()
    expect(screen.getByLabelText('Fuzzy match threshold')).toHaveValue(82)
  })

  it('create mode: picking an MT router sticks in the picker and reaches the draft', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderEditor({
      mode: 'create',
      values: baseValues,
      mtRouters: [{ id: 1, name: 'Default MT router', ...coversAll }],
      onChange,
    })

    const select = screen.getByTestId('mt-router-select')
    expect(select).toHaveValue('') // starts at "None"
    await user.selectOptions(select, '1')
    // Create mode has no server round-trip: the picker must reflect the draft,
    // not the frozen `values` prop.
    expect(select).toHaveValue('1')
    expect(onChange.mock.calls.at(-1)![0].mtRouterId).toBe(1)
  })

  it('edit mode: the picker shows the router, and its clear X saves null', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor({ values: { ...baseValues, mtRouterId: 1 } })
    const select = screen.getByTestId('mt-router-select')
    expect(select).toHaveValue('1')
    expect(within(select).queryByRole('option', { name: 'None' })).not.toBeInTheDocument()
    await user.click(screen.getByTestId('mt-router-select-clear'))
    expect(onUpdateScalars).toHaveBeenCalledWith({ mt_router_id: null })
  })

  it('hides the clear X while no router is picked', () => {
    renderEditor({ values: { ...baseValues, mtRouterId: null } })
    expect(screen.queryByTestId('mt-router-select-clear')).not.toBeInTheDocument()
  })

  // An empty router list must not be a dead end: the picker offers the MT page.
  it('offers "New MT router" on the router picker', async () => {
    const user = userEvent.setup()
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    const onChange = vi.fn()
    renderEditor({ mode: 'create', mtRouters: [], onChange })

    await user.click(screen.getByTestId('mt-router-select-action-new-mt-router'))
    expect(open).toHaveBeenCalledWith('/mt', '_blank')

    // An action isn't a selection — the router must stay untouched.
    expect(screen.getByTestId('mt-router-select')).toHaveValue('')
    expect(onChange).not.toHaveBeenCalled()
    open.mockRestore()
  })

  it('keeps the create actions off the terminology section', () => {
    renderEditor({ mode: 'create' })
    expect(screen.queryByTestId('row-action-term-bases-new-mt-router')).not.toBeInTheDocument()
  })

  it('displays current fuzzy threshold as percentage', () => {
    renderEditor()
    expect(screen.getByRole('spinbutton', { name: /fuzzy match threshold/i })).toHaveValue(75)
  })

  it('toggles MT-on-upload checkbox and calls onUpdateScalars', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor({ values: configured })

    const checkbox = screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })
    expect(checkbox).not.toBeChecked()

    await user.click(checkbox)

    expect(onUpdateScalars).toHaveBeenCalledWith({ mt_on_upload: true })
  })

  it('leaves the AI save option to the TM profile', () => {
    renderEditor({ values: configured })
    expect(screen.queryByRole('checkbox', { name: /save segments confirmed by ai only to tm/i })).toBeNull()
  })

  it('TM-on-upload checkbox toggles independently of MT-on-upload', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor({ values: configured })

    const mtCheckbox = screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })
    const tmOnUpload = screen.getByRole('checkbox', { name: /translation memory.*start or upload/i })

    // Both start unchecked. TM is NOT disabled — independent.
    expect(mtCheckbox).not.toBeChecked()
    expect(tmOnUpload).not.toBeChecked()
    expect(tmOnUpload).not.toBeDisabled()

    // Toggle TM on while MT-on-upload stays off — single-key PATCH, no cascade.
    await user.click(tmOnUpload)
    expect(onUpdateScalars).toHaveBeenCalledWith({ tm_on_upload: true })
    expect(onUpdateScalars).not.toHaveBeenCalledWith({ mt_on_upload: expect.anything() })
  })

  it('disabling MT-on-upload does NOT cascade tm_on_upload', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor({
      values: { ...configured, mtOnUpload: true, tmOnUpload: true },
    })

    const mtCheckbox = screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })
    expect(mtCheckbox).toBeChecked()

    await user.click(mtCheckbox)

    // Single-key PATCH only. The (mt=false, tm=true) combo is valid.
    expect(onUpdateScalars).toHaveBeenCalledWith({ mt_on_upload: false })
    expect(onUpdateScalars).not.toHaveBeenCalledWith({ mt_on_upload: false, tm_on_upload: false })
  })

  // Pins that there is no predict-on-upload toggle: QP+APE runs as a QE+APE
  // workflow step, not an upload phase.
  it('has no predict-on-upload toggle', () => {
    renderEditor({ values: { ...baseValues, mtOnUpload: true } })
    expect(screen.queryByRole('checkbox', { name: /predict on upload/i })).toBeNull()
  })

  // The Workflow tabs' router link opens this page with the attention key; the
  // card claims it when it renders, however late.
  it('a link to the MT router picker rings the Machine translation card and focuses the router select', () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[mtRouterPickerHref('/projects/1/settings')]}>
          <AttentionProvider>
            <SettingsEditor
              mode="edit"
              values={baseValues}
              tmCollections={[]}
              mtRouters={[{ id: 1, name: 'Default MT router', ...coversAll }]}
              termBases={[]}
              qaProfiles={qaProfiles}
              onUpdateScalars={vi.fn().mockResolvedValue(undefined)}
              onSaveTMAssignments={vi.fn().mockResolvedValue(undefined)}
              onSaveTermAssignments={vi.fn().mockResolvedValue(undefined)}
            />
          </AttentionProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.getByTestId('mt-section').dataset.attention).toBe('')
    expect(screen.getByTestId('mt-router-select')).toHaveFocus()
  })

  it('links each picked asset to where it lives, in a new tab', async () => {
    renderEditor({ values: { ...baseValues, qaProfileId: 2, mtRouterId: 1, segmentationProfileId: 2 } })
    const opens = (testId: string) => screen.getByTestId(testId)
    expect(opens('mt-router-open')).toHaveAttribute('href', '/mt?attention=mt-router-1')
    expect(opens('qa-profile-open')).toHaveAttribute('href', '/quality/2')
    expect(await screen.findByTestId('segmentation-profile-open')).toHaveAttribute('href', '/file-configurations/segmentation-profiles/2')
    // Icons only: the label is the tooltip and the accessible name.
    for (const [id, label] of [['mt-router-open', 'Open MT router'], ['qa-profile-open', 'Open QA profile'], ['segmentation-profile-open', 'Open segmentation profile']]) {
      expect(opens(id)).toHaveAttribute('target', '_blank')
      expect(opens(id)).toHaveAccessibleName(`${label} (opens in a new tab)`)
      expect(opens(id)).not.toHaveTextContent(label)
    }
    expect(screen.getByTestId('assignment-section-term-bases')).toHaveAttribute('data-resource-path', '/terminology/3')
  })

  it('offers no link while nothing is picked', () => {
    renderEditor()
    expect(screen.queryByTestId('mt-router-open')).toBeNull()
    expect(screen.queryByTestId('qa-profile-open')).toBeNull()
    expect(screen.queryByTestId('segmentation-profile-open')).toBeNull()
  })

  it('changes QA profile and calls onUpdateScalars', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor()

    const qaSelect = screen.getByTestId('qa-profile-select')
    await user.selectOptions(qaSelect, '2')

    expect(onUpdateScalars).toHaveBeenCalledWith({ qa_profile_id: 2 })
  })

  it('clears QA profile when "None" selected', async () => {
    const user = userEvent.setup()
    const { onUpdateScalars } = renderEditor({
      values: { ...baseValues, qaProfileId: 1 },
    })

    const qaSelect = screen.getByTestId('qa-profile-select')
    await user.selectOptions(qaSelect, '')

    expect(onUpdateScalars).toHaveBeenCalledWith({ qa_profile_id: null })
  })

  describe('segmentation profile', () => {
    const openPicker = () => fireEvent.click(screen.getByTestId('segmentation-mode-custom'))
    const select = () => screen.getByTestId('segmentation-profile-select') as HTMLSelectElement
    const optionLabels = () => [...select().options].filter(o => o.value !== '').map(o => o.textContent)

    it('lists only the profiles that suit the source language and preselects the suggested one', async () => {
      renderEditor({ mode: 'create', onChange: vi.fn(), onUpdateScalars: undefined, sourceLanguage: 'is' })
      expect(screen.getByTestId('segmentation-mode-default')).toBeChecked()
      expect(screen.queryByTestId('segmentation-profile-select')).toBeNull()
      await waitFor(() => expect(screen.getByTestId('segmentation-default-profile')).toHaveTextContent('Default (built-in)'))
      openPicker()
      await waitFor(() => expect(select()).toHaveValue('1'))
      expect(optionLabels()).toEqual(['Default (built-in)', 'Icelandic legal'])
    })

    it('lists every profile while there is no source language', async () => {
      renderEditor({ mode: 'create', onChange: vi.fn(), onUpdateScalars: undefined })
      openPicker()
      await waitFor(() => expect(optionLabels()).toEqual(['Default (built-in)', 'German (built-in)', 'Icelandic legal']))
      // No language marks no suggestion: the default built-in stands in.
      expect(select()).toHaveValue('1')
    })

    it('create mode: a pick reaches the draft, and a new source language it does not suit falls back to the suggested one', async () => {
      const user = userEvent.setup()
      const onChange = vi.fn()
      const props = { mode: 'create' as const, onChange, onUpdateScalars: undefined }
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      const tree = (lang: string) => (
        <QueryClientProvider client={qc}>
          <MemoryRouter>
            <SettingsEditor values={baseValues} tmCollections={[]} mtRouters={[]} termBases={[]} qaProfiles={qaProfiles} sourceLanguage={lang} {...props} />
          </MemoryRouter>
        </QueryClientProvider>
      )
      const { rerender } = render(tree('is'))
      openPicker()
      await waitFor(() => expect(optionLabels()).toContain('Icelandic legal'))
      await user.selectOptions(select(), '10')
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ segmentationProfileId: 10 }))
      expect(select()).toHaveValue('10')

      rerender(tree('de'))
      await waitFor(() => expect(screen.getByTestId('segmentation-default-profile')).toHaveTextContent('German (built-in)'))
      openPicker()
      await waitFor(() => expect(optionLabels()).toEqual(['Default (built-in)', 'German (built-in)']))
      expect(select()).toHaveValue('2')
    })

    it('clears a custom draft pick when returning to default segmentation', async () => {
      const onChange = vi.fn()
      renderEditor({ mode: 'create', sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 10 }, onChange })
      await waitFor(() => expect(select()).toHaveValue('10'))
      expect(screen.getByTestId('segmentation-mode-custom')).toBeChecked()
      fireEvent.click(screen.getByTestId('segmentation-mode-default'))
      expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ segmentationProfileId: null }))
      expect(screen.queryByTestId('segmentation-profile-select')).toBeNull()
    })

    it('saves the suggested profile when resetting a saved project', async () => {
      const { onUpdateScalars } = renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 10 } })
      await waitFor(() => expect(select()).toHaveValue('10'))
      fireEvent.click(screen.getByTestId('segmentation-mode-default'))
      expect(onUpdateScalars).toHaveBeenCalledWith({ segmentation_profile_id: 1 })
    })

    it('edit mode: a pick saves segmentation_profile_id and names the profile in the toast', async () => {
      const user = userEvent.setup()
      const { toast } = await import('sonner')
      const { onUpdateScalars } = renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 1 } })
      openPicker()
      await waitFor(() => expect(optionLabels()).toContain('Icelandic legal'))
      expect(select()).toHaveValue('1')
      await user.selectOptions(select(), '10')
      expect(onUpdateScalars).toHaveBeenCalledWith({ segmentation_profile_id: 10 })
      await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Segmentation profile set to Icelandic legal', undefined))
    })

    it('edit mode: a project whose profile was deleted shows no profile and asks for one', async () => {
      renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: null } })
      await waitFor(() => expect(optionLabels()).toEqual(['Default (built-in)', 'Icelandic legal']))
      expect(select()).toHaveValue('')
      expect(screen.getByTestId('segmentation-profile-missing')).toHaveTextContent(/^Pick a segmentation profile\.$/)
    })

    it('edit mode: a live profile that no longer suits the language says so', async () => {
      renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 99, segmentationProfileName: 'Legal' } })
      await waitFor(() => expect(optionLabels()).toEqual(['Legal (not for this language)', 'Default (built-in)', 'Icelandic legal']))
      expect(select()).toHaveValue('99')
    })

    it('puts the segmentation profile in the File configurations section', async () => {
      renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 10 } })
      const section = await screen.findByTestId('file-configurations-section')
      await waitFor(() => expect(within(section).getByTestId('segmentation-mode-custom')).toBeChecked())
      expect(within(section).getByTestId('segmentation-profile-select')).toBeInTheDocument()
    })

    it('a list that fails to load shows the error with a Retry, not a profile marked deleted', async () => {
      const user = userEvent.setup()
      const api = await import('../api')
      vi.mocked(api.listSegmentationProfiles).mockRejectedValueOnce(new Error('server unavailable'))
      renderEditor({ sourceLanguage: 'is', values: { ...baseValues, segmentationProfileId: 10, segmentationProfileName: 'Icelandic legal' } })
      const section = await screen.findByTestId('file-configurations-section')
      await waitFor(() => expect(section).toHaveTextContent("Couldn't load the segmentation profiles: server unavailable"))
      expect(screen.queryByTestId('segmentation-profile-select')).toBeNull()
      await user.click(within(section).getByRole('button', { name: 'Retry' }))
      await waitFor(() => expect(select()).toHaveValue('10'))
    })
  })

  it('in create mode calls onChange instead of onUpdateScalars', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()

    renderEditor({
      mode: 'create',
      values: { ...baseValues, mtRouterId: 1 },
      onChange,
      onUpdateScalars: undefined,
    })

    const checkbox = screen.getByRole('checkbox', { name: /machine translation.*start or upload/i })
    await user.click(checkbox)

    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ mtOnUpload: true }),
    )
  })

  it('flags a missing TM and MT router beside their own card titles, text in the tooltip only', () => {
    renderEditor({
      sourceLanguage: 'en',
      targetLanguages: ['es', 'fr'],
      values: { ...baseValues, tmAssignments: [], mtRouterId: null },
    })

    const tmCard = screen.getByTestId('tm-section')
    const mtCard = screen.getByTestId('mt-section')
    expect(within(tmCard).getByTestId('tm-coverage-warning')).toBeInTheDocument()
    expect(tmCard).toHaveTextContent('No translation memory for en→es, en→fr.')
    expect(tmCard).not.toHaveTextContent('No MT router.')
    expect(within(mtCard).getByTestId('mt-coverage-warning')).toBeInTheDocument()
    expect(mtCard).toHaveTextContent('No MT router.')
    expect(mtCard).not.toHaveTextContent(/no translation memory/i)
    expect(screen.queryByText(/missing configuration/i)).not.toBeInTheDocument()
  })

  it('shows no warning icons when the TMs cover every language and there is an MT router', () => {
    renderEditor({
      sourceLanguage: 'en',
      targetLanguages: ['de'],
      tmCollections: [{ id: 1, name: 'Default TM', source_language: 'en', target_languages: ['de'] }],
      values: { ...baseValues, tmAssignments: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0, penaltyPct: 0 }], mtRouterId: 1 },
    })

    expect(screen.queryByTestId('tm-coverage-warning')).not.toBeInTheDocument()
    expect(screen.queryByTestId('mt-coverage-warning')).not.toBeInTheDocument()
  })

  it('hides missing configuration warning in create mode', () => {
    renderEditor({
      mode: 'create',
      sourceLanguage: 'en',
      targetLanguages: ['es', 'fr'],
      values: { ...baseValues, tmAssignments: [], mtRouterId: null },
      onChange: vi.fn(),
      onUpdateScalars: undefined,
    })

    expect(screen.queryByTestId('tm-coverage-warning')).not.toBeInTheDocument()
    expect(screen.queryByTestId('mt-coverage-warning')).not.toBeInTheDocument()
  })

  describe('MT router language coverage', () => {
    const esOnly = { id: 1, name: 'Spanish router', rules: [{ target_lang: 'es' }] }

    it('names the target languages the chosen router has no engine for, beside the picker', () => {
      renderEditor({
        sourceLanguage: 'en',
        targetLanguages: ['es', 'de', 'fr'],
        mtRouters: [esOnly],
        values: { ...baseValues, mtRouterId: 1 },
      })
      const warning = within(screen.getByTestId('mt-section')).getByTestId('mt-router-coverage-warning')
      expect(warning.parentElement).toContainElement(screen.getByTestId('mt-router-select'))
      expect(screen.getByTestId('mt-section')).toHaveTextContent(
        'This router has no engine for DE, FR. Files in these languages are not machine translated.',
      )
    })

    it('stays quiet when the router has a default engine for every other language', () => {
      renderEditor({
        sourceLanguage: 'en',
        targetLanguages: ['es', 'de', 'fr'],
        mtRouters: [{ ...esOnly, default_ai_engine_id: 7 }],
        values: { ...baseValues, mtRouterId: 1 },
      })
      expect(screen.queryByTestId('mt-router-coverage-warning')).not.toBeInTheDocument()
    })

    it('shows on the New project form once the router is picked', () => {
      renderEditor({
        mode: 'create',
        sourceLanguage: 'en',
        targetLanguages: ['es', 'de'],
        mtRouters: [esOnly],
        onChange: vi.fn(),
        onUpdateScalars: undefined,
      })
      expect(screen.queryByTestId('mt-router-coverage-warning')).not.toBeInTheDocument()

      fireEvent.change(screen.getByTestId('mt-router-select'), { target: { value: '1' } })

      expect(screen.getByTestId('mt-router-coverage-warning')).toBeInTheDocument()
      expect(screen.getByTestId('mt-section')).toHaveTextContent(
        'This router has no engine for DE. Files in this language are not machine translated.',
      )
    })

    // The template page has default targets but no project languages: the
    // router is checked against them, and the other setup gaps stay off.
    it('checks routerCoverageLanguages without switching on the other gap warnings', () => {
      renderEditor({
        routerCoverageLanguages: ['es', 'de'],
        mtRouters: [esOnly],
        values: { ...baseValues, mtRouterId: 1, tmAssignments: [] },
      })
      expect(screen.getByTestId('mt-router-coverage-warning')).toBeInTheDocument()
      expect(screen.queryByTestId('tm-coverage-warning')).not.toBeInTheDocument()
      expect(screen.queryByTestId('mt-coverage-warning')).not.toBeInTheDocument()
    })
  })

  it('offers 100% as the exact-match fuzzy threshold', () => {
    renderEditor({
      values: { ...baseValues, fuzzyThreshold: 1.0 },
    })
    expect(screen.getByRole('spinbutton', { name: /fuzzy match threshold/i })).toHaveValue(100)
  })

  it('edit mode: accepts and commits any fuzzy percentage from 0 to 100', async () => {
    const { onUpdateScalars } = renderEditor()
    const percentage = screen.getByRole('spinbutton', { name: /fuzzy match threshold/i })

    fireEvent.change(percentage, { target: { value: '37' } })
    fireEvent.blur(percentage)
    expect(onUpdateScalars).toHaveBeenCalledWith({ fuzzy_threshold: 0.37 })

    // Sent once the 37 save has finished: one save per field at a time.
    fireEvent.change(percentage, { target: { value: '0' } })
    fireEvent.blur(percentage)
    await waitFor(() => expect(onUpdateScalars).toHaveBeenCalledWith({ fuzzy_threshold: 0 }))
  })

  it('edit mode: commits the penalty percentages on blur', () => {
    const { onUpdateScalars } = renderEditor()

    const sublanguage = screen.getByRole('spinbutton', { name: /language-variant mismatch penalty/i })
    fireEvent.change(sublanguage, { target: { value: '5' } })
    fireEvent.blur(sublanguage)
    // Sent as a percentage, not a fraction — the column stores 0-100.
    expect(onUpdateScalars).toHaveBeenCalledWith({ sublanguage_penalty_pct: 5 })

    const nearExact = screen.getByRole('spinbutton', { name: /near-exact penalty/i })
    fireEvent.change(nearExact, { target: { value: '0' } })
    fireEvent.blur(nearExact)
    expect(onUpdateScalars).toHaveBeenCalledWith({ near_exact_penalty_pct: 0 })

    const reverse = screen.getByRole('spinbutton', { name: /reversed tm penalty/i })
    fireEvent.change(reverse, { target: { value: '20' } })
    fireEvent.blur(reverse)
    expect(onUpdateScalars).toHaveBeenCalledWith({ reverse_penalty_pct: 20 })
  })

  it('shows the stored penalties', () => {
    renderEditor({ values: { ...baseValues, sublanguagePenaltyPct: 7, nearExactPenaltyPct: 3, reversePenaltyPct: 11 } })
    expect(screen.getByRole('spinbutton', { name: /language-variant mismatch penalty/i })).toHaveValue(7)
    expect(screen.getByRole('spinbutton', { name: /near-exact penalty/i })).toHaveValue(3)
    expect(screen.getByRole('spinbutton', { name: /reversed tm penalty/i })).toHaveValue(11)
  })

  // 0 is a meaningful setting ("these locales are equivalent"), so it must
  // survive the commit rather than being swallowed as falsy.
  it('edit mode: a zero penalty is committed, not dropped', () => {
    const { onUpdateScalars } = renderEditor({
      values: { ...baseValues, sublanguagePenaltyPct: 5 },
    })
    const sublanguage = screen.getByRole('spinbutton', { name: /language-variant mismatch penalty/i })
    fireEvent.change(sublanguage, { target: { value: '0' } })
    fireEvent.blur(sublanguage)
    expect(onUpdateScalars).toHaveBeenCalledWith({ sublanguage_penalty_pct: 0 })
  })

  it('create mode: toggling MT-on-upload after adding TM does not clobber TM', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()

    renderEditor({
      mode: 'create',
      values: { ...baseValues, mtRouterId: 1 },
      onChange,
      onUpdateScalars: undefined,
    })

    // 1. Choose where the TMs come from, then add a TM draft
    await user.selectOptions(screen.getByTestId('tm-profile-select'), 'custom')
    await user.click(screen.getByTestId('draft-translation-memory'))

    // 2. Toggle MT-on-upload checkbox
    await user.click(screen.getByRole('checkbox', { name: /machine translation.*start or upload/i }))

    // The last onChange call should contain BOTH the TM assignment AND the toggled flag.
    // Bug: scalar change would spread stale `values` and clobber TM.
    const lastCall = onChange.mock.calls[onChange.mock.calls.length - 1][0]
    expect(lastCall.tmAssignments.length).toBe(1)
    expect(lastCall.mtOnUpload).toBe(true)
  })

  // ─── Inline-create integration (SettingsEditor owns dialog state) ──────

  it('inline-create TM: clicking "Create New" in TM AssignmentSection opens the TM dialog', async () => {
    const user = userEvent.setup()
    renderEditor()

    expect(screen.queryByTestId('create-tm-dialog')).not.toBeInTheDocument()

    await user.click(screen.getByTestId('create-new-translation-memory'))

    expect(screen.getByTestId('create-tm-dialog')).toBeInTheDocument()
  })

  it('inline-create TM: firing onCreated resolves the promise with { id }', async () => {
    const user = userEvent.setup()
    renderEditor()

    await user.click(screen.getByTestId('create-new-translation-memory'))
    expect(screen.getByTestId('create-tm-dialog')).toBeInTheDocument()

    // Capture the pending promise from window
    const pendingPromise = (window as CreateNewWindow).__lastCreateNewPromise
    expect(pendingPromise).toBeDefined()

    // Fire onCreated via the mock dialog
    await user.click(screen.getByTestId('tm-dialog-created'))

    const result = await pendingPromise
    expect(result).toEqual({ id: 99 })

    // Dialog should be closed now
    expect(screen.queryByTestId('create-tm-dialog')).not.toBeInTheDocument()
  })

  it('inline-create TM: firing onClose resolves the promise with null (cancelled)', async () => {
    const user = userEvent.setup()
    renderEditor()

    await user.click(screen.getByTestId('create-new-translation-memory'))
    const pendingPromise = (window as CreateNewWindow).__lastCreateNewPromise

    await user.click(screen.getByTestId('tm-dialog-close'))

    const result = await pendingPromise
    expect(result).toBeNull()
    expect(screen.queryByTestId('create-tm-dialog')).not.toBeInTheDocument()
  })

  // Re-entry guard: double-click or rapid re-open while the first dialog is
  // still in flight should not leak the first promise. The second call
  // resolves immediately with null.
  it('inline-create TM: second call while dialog already open resolves immediately with null (re-entry guard)', async () => {
    const user = userEvent.setup()
    renderEditor()

    // First click opens the dialog
    await user.click(screen.getByTestId('create-new-translation-memory'))
    const firstPromise = (window as CreateNewWindow).__lastCreateNewPromise
    expect(screen.getByTestId('create-tm-dialog')).toBeInTheDocument()

    // Second click while dialog still open — should resolve immediately with null
    await user.click(screen.getByTestId('create-new-translation-memory'))
    const secondPromise = (window as CreateNewWindow).__lastCreateNewPromise
    expect(secondPromise).not.toBe(firstPromise)

    const secondResult = await secondPromise
    expect(secondResult).toBeNull()

    // First dialog still open, first promise still pending
    expect(screen.getByTestId('create-tm-dialog')).toBeInTheDocument()

    // Fire onCreated for the first dialog — the first promise resolves
    await user.click(screen.getByTestId('tm-dialog-created'))
    const firstResult = await firstPromise
    expect(firstResult).toEqual({ id: 99 })
  })

  it('inline-create Term base: clicking "Create New" in Terminology AssignmentSection opens the TB dialog', async () => {
    const user = userEvent.setup()
    renderEditor()

    expect(screen.queryByTestId('create-tb-dialog')).not.toBeInTheDocument()

    await user.click(screen.getByTestId('create-new-term-bases'))

    expect(screen.getByTestId('create-tb-dialog')).toBeInTheDocument()
  })

  it('inline-create TM section has the callback but MT section does not (MT is excluded by design)', () => {
    renderEditor()

    // TM has the button (onCreateNewResource was passed)
    expect(screen.getByTestId('create-new-translation-memory')).toBeInTheDocument()
    // Term base has the button
    expect(screen.getByTestId('create-new-term-bases')).toBeInTheDocument()
    // MT does NOT — inline-create is not supported for MT engines (too complex)
    expect(screen.queryByTestId('create-new-machine-translation')).not.toBeInTheDocument()
  })
})

describe('SettingsEditor — followed TM profile', () => {
  const tmProfiles = [{ id: 7, name: 'Acme' }]
  // A followed profile's settings start collapsed; the toggle reveals them.
  const expandProfileSettings = () => {
    expect(screen.queryByTestId('tm-profile-settings')).toBeNull()
    fireEvent.click(screen.getByTestId('tm-profile-settings-toggle'))
    expect(screen.getByTestId('tm-profile-settings')).toBeInTheDocument()
  }

  it('collapses the profile settings by default and summarises them on the toggle', () => {
    renderEditor({
      tmProfiles,
      values: { ...baseValues, fuzzyThreshold: 0.6, tmProfileId: 7, tmProfileName: 'Acme', tmProfileUsageCount: 2,
        tmAssignments: [{ id: 1, tmId: 1, mode: 'read', priority: 0 }] },
    })
    expect(screen.queryByTestId('tm-scoring')).toBeNull()
    expect(screen.getByTestId('tm-profile-settings-toggle')).toHaveTextContent('Show profile settings — 1 TM · 60% threshold')
    expandProfileSettings()
    expect(screen.getByTestId('tm-scoring')).toBeInTheDocument()
    expect(screen.getByTestId('tm-profile-settings-toggle')).toHaveTextContent(/Hide profile settings/)
  })

  it('adds the TMs\' combined entries to the collapsed summary', () => {
    renderEditor({
      tmProfiles,
      tmCollections: [{ id: 1, name: 'Big', entry_count: 1200 }, { id: 2, name: 'Small', entry_count: 34 }, { id: 3, name: 'Unused', entry_count: 9 }],
      values: { ...baseValues, fuzzyThreshold: 0.6, tmProfileId: 7, tmProfileName: 'Acme', tmProfileUsageCount: 2,
        tmAssignments: [{ id: 1, tmId: 1, mode: 'read', priority: 0 }, { id: 2, tmId: 2, mode: 'read', priority: 1 }] },
    })
    expect(screen.getByTestId('tm-profile-settings-toggle')).toHaveTextContent('Show profile settings — 2 TMs · 1,234 entries · 60% threshold')
  })

  it('custom (unlinked) settings are never collapsed', () => {
    renderEditor({ tmProfiles })
    expect(screen.queryByTestId('tm-profile-settings-toggle')).toBeNull()
    expect(screen.getByTestId('tm-scoring')).toBeInTheDocument()
  })

  it('edits the profile in place when nothing else follows it, and routes scoring commits to the profile', async () => {
    const api = await import('../api')
    const { onUpdateScalars } = renderEditor({
      tmProfiles,
      values: { ...baseValues, tmProfileId: 7, tmProfileName: 'Acme', tmProfileUsageCount: 1 },
    })
    expect(screen.getByTestId('tm-profile-linked')).toHaveAttribute('data-editable', 'true')
    expandProfileSettings()
    expect(screen.getByTestId('tm-scoring')).not.toHaveAttribute('data-readonly', 'true')
    const fuzzy = screen.getByLabelText('Fuzzy match threshold')
    expect(fuzzy).toBeEnabled()
    fireEvent.change(fuzzy, { target: { value: '60' } })
    fireEvent.blur(fuzzy, { target: { value: '60' } })
    await waitFor(() => expect(api.updateTMProfile).toHaveBeenCalledWith(7, { fuzzy_threshold: 0.6 }, { maxFollowers: 1 }))
    expect(onUpdateScalars).not.toHaveBeenCalled()
  })

  it('a refused profile save puts the stored value back, and the same value can be saved again', async () => {
    const api = await import('../api')
    vi.mocked(api.updateTMProfile).mockClear().mockRejectedValueOnce(new Error('server unavailable'))
    renderEditor({ tmProfiles, values: { ...baseValues, tmProfileId: 7, tmProfileName: 'Acme', tmProfileUsageCount: 1 } })
    expandProfileSettings()
    const field = screen.getByLabelText('Near-exact penalty')
    fireEvent.change(field, { target: { value: '3' } })
    fireEvent.blur(field)
    await waitFor(() => expect(field).toHaveValue(1))

    fireEvent.change(field, { target: { value: '3' } })
    fireEvent.blur(field)
    await waitFor(() => expect(api.updateTMProfile).toHaveBeenCalledTimes(2))
    expect(api.updateTMProfile).toHaveBeenLastCalledWith(7, { near_exact_penalty_pct: 3 }, { maxFollowers: 1 })
  })

  it('shows the profile read-only once another project or template follows it', () => {
    renderEditor({
      tmProfiles,
      values: { ...baseValues, tmProfileId: 7, tmProfileName: 'Acme', tmProfileUsageCount: 2 },
    })
    expect(screen.getByTestId('tm-profile-linked')).not.toHaveAttribute('data-editable')
    expandProfileSettings()
    expect(screen.getByTestId('tm-scoring')).toHaveAttribute('data-readonly', 'true')
    expect(screen.getByLabelText('Fuzzy match threshold')).toBeDisabled()
  })

  it('treats an unknown follower count as shared', () => {
    renderEditor({ tmProfiles, values: { ...baseValues, tmProfileId: 7, tmProfileName: 'Acme' } })
    expandProfileSettings()
    expect(screen.getByTestId('tm-scoring')).toHaveAttribute('data-readonly', 'true')
  })
})

// The scoring fields save while typing: each save confirms with one toast that
// the next replaces, and a save the server refuses is undone in the field.
describe('SettingsEditor scoring saves', () => {
  it('confirm with the shared scoring toast id', async () => {
    const { toast } = await import('sonner')
    const { onUpdateScalars } = renderEditor()
    const field = screen.getByLabelText('Near-exact penalty')
    fireEvent.change(field, { target: { value: '3' } })
    fireEvent.blur(field)
    await waitFor(() => expect(onUpdateScalars).toHaveBeenCalledWith({ near_exact_penalty_pct: 3 }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(expect.any(String), { id: 'tm-scoring-saved' }))
  })

  // The field saves after a pause while it still has focus: disabling it for
  // that save would drop the focus, and the keys typed next with it.
  it('a scoring field stays usable while its own save is on its way', async () => {
    let finish: () => void = () => {}
    const onUpdateScalars = vi.fn(() => new Promise<void>(r => { finish = r }))
    renderEditor({ onUpdateScalars })
    const field = screen.getByLabelText('Near-exact penalty')
    act(() => field.focus())
    fireEvent.change(field, { target: { value: '3' } })
    await waitFor(() => expect(onUpdateScalars).toHaveBeenCalledWith({ near_exact_penalty_pct: 3 }))
    expect(field).toBeEnabled()
    expect(field).toHaveFocus()
    await act(async () => { finish() })
  })

  it('a refused save puts the stored value back, and the same value can be saved again', async () => {
    const onUpdateScalars = vi.fn().mockRejectedValueOnce(new Error('server unavailable')).mockResolvedValueOnce(undefined)
    renderEditor({ onUpdateScalars })
    const field = screen.getByLabelText('Near-exact penalty')
    fireEvent.change(field, { target: { value: '3' } })
    fireEvent.blur(field)
    await waitFor(() => expect(field).toHaveValue(1))

    fireEvent.change(field, { target: { value: '3' } })
    fireEvent.blur(field)
    await waitFor(() => expect(onUpdateScalars).toHaveBeenCalledTimes(2))
  })
})
