import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import AnalysisBands from './AnalysisBands'
import { expectTooltip } from '@/test/tooltip'
import { orgBands } from '@/test/fixtures/analysis'
import type { AnalysisBandsSetup } from '@/lib/analysis-bands'

const api = vi.hoisted(() => ({ getOrgSettings: vi.fn(), updateOrgSettings: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))

const settings = (bands: AnalysisBandsSetup) => ({ open_registration: false, domain: null, domain_portal_human: false, count_numbers_as_words: true, analysis_bands: bands })

beforeEach(() => {
  api.getOrgSettings.mockReset().mockResolvedValue(settings(orgBands()))
  api.updateOrgSettings.mockReset().mockImplementation(async (s: { analysis_bands: AnalysisBandsSetup }) => settings(s.analysis_bands))
})
afterEach(cleanup)

function renderCard() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><AnalysisBands /></QueryClientProvider>)
}

const type = (testId: string, value: string) => fireEvent.change(screen.getByTestId(testId), { target: { value } })

describe('Organization analysis bands', () => {
  it('lists every band with its weight in order, and Save stays off until one changes', async () => {
    renderCard()
    expect(await screen.findByTestId('org-analysis-bands-start-0')).toHaveValue(85)
    const rows = screen.getAllByRole('listitem').map(li => li.getAttribute('data-testid'))
    expect(rows.filter(Boolean)).toEqual([
      'org-analysis-bands-row-repetitions', 'org-analysis-bands-row-tm_101', 'org-analysis-bands-row-tm_100',
      'org-analysis-bands-row', 'org-analysis-bands-row',
      'org-analysis-bands-row-new', 'org-analysis-bands-row-qe',
    ])
    expect(screen.getByTestId('org-analysis-bands-weight-0')).toHaveValue(50)
    expect(screen.getByTestId('org-analysis-bands-weight-new')).toHaveValue(100)
    expect(screen.getByTestId('org-analysis-bands-save')).toHaveAttribute('aria-disabled', 'true')
  })

  it('saves the whole list, fuzzy bands sorted highest first with their weights', async () => {
    renderCard()
    await screen.findByTestId('org-analysis-bands-start-0')
    type('org-analysis-bands-weight-qe', '20')
    type('org-analysis-bands-weight-tm_101', '5')
    fireEvent.click(screen.getByTestId('org-analysis-bands-add'))
    // The new band starts 10 below the lowest, at the New weight.
    expect(screen.getByTestId('org-analysis-bands-start-2')).toHaveValue(55)
    expect(screen.getByTestId('org-analysis-bands-weight-2')).toHaveValue(100)
    type('org-analysis-bands-start-2', '95')
    type('org-analysis-bands-weight-2', '10')
    fireEvent.click(screen.getByTestId('org-analysis-bands-save'))
    await waitFor(() => expect(api.updateOrgSettings).toHaveBeenCalledWith({
      analysis_bands: orgBands({
        tm_101: 5, qe: 20,
        fuzzy: [{ min: 95, weight_pct: 10 }, { min: 85, weight_pct: 50 }, { min: 65, weight_pct: 100 }],
      }),
    }))
    await waitFor(() => expect(screen.getByTestId('org-analysis-bands-save')).toHaveAttribute('aria-disabled', 'true'))
    expect(toast.success).toHaveBeenCalled()
  })

  it('removes a fuzzy band, but never the last one', async () => {
    renderCard()
    fireEvent.click(await screen.findByTestId('org-analysis-bands-remove-0'))
    expect(screen.getAllByTestId('org-analysis-bands-row')).toHaveLength(1)
    expect(screen.getByTestId('org-analysis-bands-remove-0')).toBeDisabled()
    fireEvent.click(screen.getByTestId('org-analysis-bands-save'))
    await waitFor(() => expect(api.updateOrgSettings).toHaveBeenCalledWith({
      analysis_bands: orgBands({ fuzzy: [{ min: 65, weight_pct: 100 }] }),
    }))
  })

  it('a start or weight that cannot be saved turns Save off and says why', async () => {
    renderCard()
    await screen.findByTestId('org-analysis-bands-start-0')
    type('org-analysis-bands-start-0', '65')
    const save = screen.getByTestId('org-analysis-bands-save')
    expect(save).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('alert')).toHaveTextContent('Two bands cannot start at the same percent.')
    await expectTooltip(save, 'Fix the bands first.')

    type('org-analysis-bands-start-0', '85')
    type('org-analysis-bands-weight-repetitions', '101')
    expect(screen.getByRole('alert')).toHaveTextContent('A weight must be a whole number from 0 to 100.')
    expect(screen.getByTestId('org-analysis-bands-weight-repetitions')).toHaveAttribute('aria-invalid', 'true')
    fireEvent.click(save)
    expect(api.updateOrgSettings).not.toHaveBeenCalled()
  })

  it('keeps every weight editable while a start cannot be saved', async () => {
    renderCard()
    await screen.findByTestId('org-analysis-bands-start-0')
    type('org-analysis-bands-start-0', '')
    expect(screen.getByTestId('org-analysis-bands-weight-0')).toHaveValue(50)
    expect(screen.getByTestId('org-analysis-bands-weight-1')).toHaveValue(100)
  })
})
