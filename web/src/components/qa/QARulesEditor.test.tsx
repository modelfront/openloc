import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { QaRule } from '@/types/generated'
import QAProfilePage from '@/pages/qa-profiles/QAProfilePage'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const languages = [{ language: 'es', decimal: '.', group: ',' }]
const numberFormatRule = { id: 5, profile_id: 1, check_type: 'number_format', enabled: true, severity: 'warning', config: { mode: 'require', languages } }
const mockUpsert = vi.fn()
const mockUpsertMany = vi.fn()
const mockGetProfile = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ApiError: (await importOriginal<typeof import('@/api')>()).ApiError,
  getQAProfile: () => mockGetProfile(),
  upsertQARule: (...args: unknown[]) => mockUpsert(...args),
  upsertQARules: (...args: unknown[]) => mockUpsertMany(...args),
  duplicateQAProfile: vi.fn(),
  updateQAProfile: vi.fn(),
  exportQAProfile: vi.fn(),
  replaceQAProfileRules: vi.fn(),
  saveQARegexRule: vi.fn(),
  deleteQARule: vi.fn(),
  listLanguages: () => Promise.resolve([{ code: 'es', name: 'Spanish' }, { code: 'fr', name: 'French' }]),
}))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

// The server: a save stores the rule and answers with it; a fetch returns what is stored.
let stored: QaRule[] = []
const put = (rule: QaRule) => {
  stored = stored.some(r => r.id === rule.id) ? stored.map(r => (r.id === rule.id ? rule : r)) : [...stored, rule]
  return rule
}
beforeEach(() => {
  vi.clearAllMocks()
  stored = [numberFormatRule as unknown as QaRule]
  let nextId = 100
  const save = (checkType: string, enabled: boolean, severity: string, config: unknown) => {
    const old = stored.find(r => r.check_type === checkType)
    return put({ ...(old ?? { id: nextId++, profile_id: 1, check_type: checkType }), enabled, severity, config } as QaRule)
  }
  mockUpsert.mockImplementation((_p: number, checkType: string, enabled: boolean, severity: string, config: unknown) =>
    Promise.resolve(save(checkType, enabled, severity, config)))
  mockUpsertMany.mockImplementation((_p: number, writes: { checkType: string; enabled: boolean; severity: string; config?: unknown }[]) =>
    Promise.resolve(writes.map(w => save(w.checkType, w.enabled, w.severity, w.config ?? {}))))
  mockGetProfile.mockImplementation(() => Promise.resolve({ profile: { id: 1, name: 'Strict', description: '' }, rules: stored }))
})

function renderPage() {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/quality/1']}>
        <Routes><Route path="/quality/:profileId" element={<QAProfilePage />} /></Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return user
}

async function openNumberFormatRow() {
  const user = renderPage()
  return { user, row: await screen.findByTestId('qa-rule-number_format') }
}

describe('QA profile check groups', () => {
  it('lists the checks in their groups, in order', async () => {
    renderPage()
    await screen.findByTestId('qa-rules-panel')
    const groups = ['completeness', 'tags', 'numbers', 'terminology', 'consistency', 'length', 'typography', 'custom']
    const sections = screen.getAllByTestId(/^qa-group-[a-z]+$/)
    expect(sections.map(s => s.dataset.testid)).toEqual(groups.map(g => `qa-group-${g}`))
    const checksOf = (group: string) => within(screen.getByTestId(`qa-group-${group}`))
      .queryAllByTestId(/^qa-rule-/).map(r => r.dataset.testid?.replace('qa-rule-', ''))
    expect(checksOf('completeness')).toEqual(['empty_target', 'target_identical_to_source'])
    expect(checksOf('tags')).toEqual(['tag_checks', 'placeables'])
    expect(checksOf('numbers')).toEqual(['number_consistency', 'number_format', 'date_consistency', 'time_consistency', 'unit_conversion'])
    expect(checksOf('terminology')).toEqual(['terminology', 'forbidden_terms'])
    expect(checksOf('consistency')).toEqual(['consistency'])
    expect(checksOf('length')).toEqual(['length_limit'])
    expect(checksOf('typography')).toEqual(['punctuation', 'whitespace'])
    expect(within(screen.getByTestId('qa-group-custom')).getByTestId('qa-regex-rules')).toBeInTheDocument()
    // The Numbers group says that Dates, Times and Units take their numbers over.
    expect(within(screen.getByTestId('qa-group-numbers')).getByText(/compared by that check instead of by Number consistency/)).toBeInTheDocument()
  })

  it('collapses and reopens a group', async () => {
    const user = renderPage()
    const group = await screen.findByTestId('qa-group-numbers')
    const header = within(group).getByRole('button', { name: /Numbers & locale/ })
    expect(header).toHaveAttribute('aria-expanded', 'true')

    await user.click(header)
    expect(header).toHaveAttribute('aria-expanded', 'false')
    expect(within(group).queryByTestId('qa-rule-number_consistency')).toBeNull()
    // The other groups stay open.
    expect(screen.getByTestId('qa-rule-empty_target')).toBeInTheDocument()

    await user.click(header)
    expect(within(group).getByTestId('qa-rule-number_consistency')).toBeInTheDocument()
  })

  it('puts every check of a group at one severity in one request, keeping each config', async () => {
    const user = renderPage()
    const actions = await screen.findByTestId('qa-group-actions-numbers')

    await user.click(within(actions).getByText('Error'))
    await waitFor(() => expect(mockUpsertMany).toHaveBeenCalledTimes(1))
    expect(mockUpsert).not.toHaveBeenCalled()
    const [profileId, writes] = mockUpsertMany.mock.calls[0]
    expect(profileId).toBe(1)
    expect(writes).toEqual([
      { checkType: 'number_consistency', enabled: true, severity: 'error', config: undefined },
      { checkType: 'number_format', enabled: true, severity: 'error', config: { mode: 'require', languages } },
      { checkType: 'date_consistency', enabled: true, severity: 'error', config: undefined },
      { checkType: 'time_consistency', enabled: true, severity: 'error', config: undefined },
      { checkType: 'unit_conversion', enabled: true, severity: 'error', config: undefined },
    ])
    // Every row of the group now shows Error, and the group's own control too.
    const group = screen.getByTestId('qa-group-numbers')
    await waitFor(() => expect(within(group).getByTestId('qa-rule-unit_conversion').textContent).toContain('Error'))
    expect(within(group).getByTestId('qa-number-format-languages')).toBeInTheDocument()
    // Other groups are untouched.
    expect(writes.some((w: { checkType: string }) => w.checkType === 'empty_target')).toBe(false)
  })

  it('keeps Match term domain on when the terminology severity or its group changes', async () => {
    stored = [{ id: 7, profile_id: 1, check_type: 'terminology', enabled: true, severity: 'error', config: { match_domain: true } }] as unknown as QaRule[]
    const user = renderPage()
    const row = await screen.findByTestId('qa-rule-terminology')
    await user.click(within(row).getByText('Warning'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledWith(1, 'terminology', true, 'warning', { match_domain: true }))

    await user.click(within(screen.getByTestId('qa-group-actions-terminology')).getByText('Info'))
    await waitFor(() => expect(mockUpsertMany).toHaveBeenCalledTimes(1))
    expect(mockUpsertMany.mock.calls[0][1]).toContainEqual({ checkType: 'terminology', enabled: true, severity: 'info', config: { match_domain: true } })
  })

  it('switches a whole group off in one request, each check keeping its severity', async () => {
    stored = [
      { id: 1, profile_id: 1, check_type: 'punctuation', enabled: true, severity: 'info', config: {} },
      { id: 2, profile_id: 1, check_type: 'whitespace', enabled: true, severity: 'error', config: { multiple_spaces: false } },
    ] as unknown as QaRule[]
    const user = renderPage()
    const actions = await screen.findByTestId('qa-group-actions-typography')
    await user.click(within(actions).getByText('Disabled'))
    await waitFor(() => expect(mockUpsertMany).toHaveBeenCalledTimes(1))
    expect(mockUpsertMany.mock.calls[0][1]).toEqual([
      { checkType: 'punctuation', enabled: false, severity: 'info', config: undefined },
      { checkType: 'whitespace', enabled: false, severity: 'error', config: { multiple_spaces: false, leading_trailing: true, before_punctuation: true } },
    ])
    await waitFor(() => expect(within(screen.getByTestId('qa-rule-whitespace')).queryByTestId('qa-sub-checks-whitespace')).toBeNull())
  })
})

describe('QA profile Length limit rule', () => {
  const lengthRule = (config: unknown, enabled = true) =>
    [{ id: 9, profile_id: 1, check_type: 'length_limit', enabled, severity: 'error', config }] as unknown as QaRule[]

  it('shows the fixed limit while on, empty when the rule has none', async () => {
    stored = lengthRule({})
    renderPage()
    expect(await screen.findByTestId('qa-length-limit-fixed')).toHaveValue(null)
  })

  it('hides the fixed limit while the check is off', async () => {
    stored = lengthRule({ max_length: 30 }, false)
    renderPage()
    await screen.findByTestId('qa-rule-length_limit')
    expect(screen.queryByTestId('qa-length-limit-fixed')).toBeNull()
  })

  it('saves a typed fixed limit on blur, and an emptied field as no fixed limit', async () => {
    stored = lengthRule({})
    const user = renderPage()
    const field = await screen.findByTestId('qa-length-limit-fixed')
    await user.type(field, '30')
    await user.tab()
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledWith(1, 'length_limit', true, 'error', { max_length: 30 }))
    expect(mockUpsert).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(screen.getByTestId('qa-length-limit-fixed')).toHaveValue(30))

    await user.clear(screen.getByTestId('qa-length-limit-fixed'))
    await user.tab()
    await waitFor(() => expect(mockUpsert).toHaveBeenLastCalledWith(1, 'length_limit', true, 'error', { max_length: 0 }))
  })

  it('keeps the fixed limit when the severity or the group changes', async () => {
    stored = lengthRule({ max_length: 30 })
    const user = renderPage()
    const row = await screen.findByTestId('qa-rule-length_limit')
    expect(within(row).getByTestId('qa-length-limit-fixed')).toHaveValue(30)
    await user.click(within(row).getByText('Warning'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledWith(1, 'length_limit', true, 'warning', { max_length: 30 }))

    await user.click(within(screen.getByTestId('qa-group-actions-length')).getByText('Info'))
    await waitFor(() => expect(mockUpsertMany).toHaveBeenCalledTimes(1))
    expect(mockUpsertMany.mock.calls[0][1]).toEqual([{ checkType: 'length_limit', enabled: true, severity: 'info', config: { max_length: 30 } }])
  })

  it('puts the stored limit back when the server refuses the save', async () => {
    stored = lengthRule({ max_length: 30 })
    mockUpsert.mockRejectedValueOnce(new Error('refused'))
    const user = renderPage()
    const field = await screen.findByTestId('qa-length-limit-fixed')
    await user.clear(field)
    await user.type(field, '40')
    await user.tab()
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledWith(1, 'length_limit', true, 'error', { max_length: 40 }))
    await waitFor(() => expect(screen.getByTestId('qa-length-limit-fixed')).toHaveValue(30))
  })
})

describe('QA profile Number format rule', () => {
  it('keeps the language formats when the severity or the mode changes, each save starting from the last', async () => {
    const { user, row } = await openNumberFormatRow()
    expect(within(row).getByTestId('qa-number-format-languages')).toBeInTheDocument()
    // The controls are held still while a save runs.
    const settled = () => waitFor(() => expect(within(row).getByText('Info')).not.toBeDisabled())

    await user.click(within(row).getByText('Error'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(1))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, 'number_format', true, 'error', { mode: 'require', languages })
    await settled()

    await user.click(within(row).getByRole('radio', { name: 'Source or target format' }))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(2))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, 'number_format', true, 'error', { mode: 'allow', languages })
    await settled()

    await user.click(within(row).getByText('Disabled'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(3))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, 'number_format', false, 'error', { mode: 'allow', languages })
    // Off: the list is hidden but kept, and back on it shows again.
    await waitFor(() => expect(within(row).queryByTestId('qa-number-format-languages')).toBeNull())
    await settled()

    await user.click(within(row).getByText('Warning'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(4))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, 'number_format', true, 'warning', { mode: 'allow', languages })
    expect(await within(row).findByTestId('qa-number-format-language-es')).toBeInTheDocument()
  })

  it('builds the next save on the one just saved, before the profile is fetched again', async () => {
    const { user, row } = await openNumberFormatRow()
    const withFrench = [...languages, { language: 'fr', decimal: ',', group: ' ' }]
    // The refetch after the save has not come back yet.
    mockGetProfile.mockReturnValue(new Promise(() => {}))

    await user.type(within(row).getByTestId('lang'), 'fr')
    await user.selectOptions(within(row).getByTestId('qa-number-format-new-format'), JSON.stringify([',', ' ']))
    await user.click(within(row).getByTestId('qa-number-format-add'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(within(row).getByTestId('qa-number-format-language-fr')).toBeInTheDocument())

    await user.click(within(row).getByRole('radio', { name: 'Source or target format' }))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(2))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, 'number_format', true, 'warning', { mode: 'allow', languages: withFrench })
  })

  it('keeps the rule controls still while a save is in flight', async () => {
    const { user, row } = await openNumberFormatRow()
    mockUpsert.mockReturnValue(new Promise(() => {}))
    await user.click(within(row).getByText('Error'))
    await waitFor(() => expect(within(row).getByRole('radio', { name: 'Source or target format' })).toBeDisabled())
    expect(within(row).getByText('Info')).toBeDisabled()
    // A group action waits too: it would race the save in flight.
    expect(within(screen.getByTestId('qa-group-actions-numbers')).getByText('Info')).toBeDisabled()
  })
})

// Rules whose config is a set of sub-checks: the sub-check to switch off, and
// the config before and after.
const subCheckRules = [
  {
    checkType: 'placeables', label: /Alphanumerics/,
    on: { urls_emails: true, codes: true, variables: true },
    off: { urls_emails: true, codes: false, variables: true },
  },
  {
    checkType: 'whitespace', label: /Space before punctuation/,
    on: { multiple_spaces: true, leading_trailing: true, before_punctuation: true },
    off: { multiple_spaces: true, leading_trailing: true, before_punctuation: false },
  },
]

describe.each(subCheckRules)('QA profile $checkType rule', ({ checkType, label, on, off }) => {
  it('shows its three sub-checks while on, and saves each change with all three', async () => {
    stored = [{ id: 7, profile_id: 1, check_type: checkType, enabled: false, severity: 'warning', config: {} }] as unknown as QaRule[]
    const user = renderPage()
    const row = await screen.findByTestId(`qa-rule-${checkType}`)
    expect(within(row).queryByTestId(`qa-sub-checks-${checkType}`)).toBeNull()

    await user.click(within(row).getByText('Warning'))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(1))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, checkType, true, 'warning', on)
    const subs = await within(row).findByTestId(`qa-sub-checks-${checkType}`)
    expect(within(subs).getAllByRole('checkbox').map(c => (c as HTMLInputElement).checked)).toEqual([true, true, true])

    await user.click(within(subs).getByLabelText(label))
    await waitFor(() => expect(mockUpsert).toHaveBeenCalledTimes(2))
    expect(mockUpsert).toHaveBeenLastCalledWith(1, checkType, true, 'warning', off)
  })
})
