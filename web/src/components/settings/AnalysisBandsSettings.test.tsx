import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AnalysisBandsSettings } from './AnalysisBandsSettings'
import { orgBands } from '@/test/fixtures/analysis'
import type { AnalysisBandsSetup } from '@/lib/analysis-bands'

vi.mock('@/api/auth', () => ({ getMe: async () => ({ role: 'owner' }) }))
const api = vi.hoisted(() => ({ getOrgSettings: vi.fn() }))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

afterEach(cleanup)

const own = orgBands({ tm_100: 20, fuzzy: [{ min: 95, weight_pct: 25 }, { min: 75, weight_pct: 60 }], qe: 10 })

function renderCard(value: AnalysisBandsSetup | null, onChange = vi.fn()) {
  api.getOrgSettings.mockResolvedValue({ analysis_bands: orgBands() })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <AnalysisBandsSettings value={value} onChange={onChange} disabled={false} />
    </QueryClientProvider>,
  )
  return onChange
}

describe('AnalysisBandsSettings', () => {
  it("follows the organization's bands and names them with their weights, with no list", async () => {
    renderCard(null)
    expect(await screen.findByText('85–99% at 50%, 65–84% at 100%, New at 100%')).toBeInTheDocument()
    expect(screen.getByTestId('analysis-mode-default')).toBeChecked()
    expect(screen.queryByTestId('analysis-bands')).toBeNull()
    expect(screen.getByTestId('analysis-mode')).toHaveTextContent(/Default analysis\s*Custom weights and bands/)
    const preview = screen.getByRole('button', { name: '85–99% at 50%, 65–84% at 100%, New at 100%' })
    fireEvent.click(preview)
    expect(screen.getByRole('table', { name: 'Default analysis bands' })).toHaveTextContent('85–99%50%')
    expect(screen.queryByRole('spinbutton')).toBeNull()
    expect(await screen.findByRole('link', { name: 'Edit organization default' })).toHaveAttribute('href', '/org/settings?attention=analysis-bands')
    fireEvent.click(preview)
    expect(screen.queryByTestId('analysis-bands')).toBeNull()
  })

  it("a read-only view does not read the organization's settings", () => {
    api.getOrgSettings.mockClear()
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <AnalysisBandsSettings value={own} onChange={() => {}} disabled readOnly />
      </QueryClientProvider>,
    )
    expect(api.getOrgSettings).not.toHaveBeenCalled()
    expect(screen.getByTestId('analysis-bands-start-0')).toBeDisabled()
    expect(screen.getByTestId('analysis-bands-weight-new')).toBeDisabled()
  })

  it("leaving the organization's bands starts from them, weights included", async () => {
    const onChange = renderCard(null)
    await screen.findByText('85–99% at 50%, 65–84% at 100%, New at 100%')
    fireEvent.click(screen.getByTestId('analysis-mode-custom'))
    expect(onChange).toHaveBeenCalledWith(orgBands())
  })

  it('own bands show every band with an editable weight; a change saves on leaving the field', async () => {
    const onChange = renderCard(own)
    expect(screen.getByTestId('analysis-mode-default')).not.toBeChecked()
    expect(screen.getAllByTestId('analysis-bands-row')).toHaveLength(2)
    expect(screen.getByTestId('analysis-bands-weight-0')).toHaveValue(25)
    expect(screen.getByTestId('analysis-bands-weight-tm_100')).toHaveValue(20)

    const weight = screen.getByTestId('analysis-bands-weight-1')
    fireEvent.change(weight, { target: { value: '55' } })
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.blur(weight)
    expect(onChange).toHaveBeenLastCalledWith({ ...own, fuzzy: [{ min: 95, weight_pct: 25 }, { min: 75, weight_pct: 55 }] })
  })

  it('a start typed out of order is saved sorted, keeping its weight, and its row stays where it is', async () => {
    const onChange = renderCard(own)
    const start = screen.getByTestId('analysis-bands-start-1')
    fireEvent.change(start, { target: { value: '98' } })
    // A row's end follows its own start while the rows are not yet sorted.
    expect(screen.getAllByTestId('analysis-bands-row')[1]).toHaveTextContent('to 99%')
    expect(screen.getAllByTestId('analysis-bands-row')[0]).toHaveTextContent('to 97%')
    fireEvent.keyDown(start, { key: 'Enter' })
    expect(onChange).toHaveBeenLastCalledWith({ ...own, fuzzy: [{ min: 98, weight_pct: 60 }, { min: 95, weight_pct: 25 }] })
    // The edited row does not jump: the next field (its weight) is still the
    // weight of the band just typed.
    expect(screen.getByTestId('analysis-bands-start-1')).toHaveValue(98)
    expect(screen.getByTestId('analysis-bands-weight-1')).toHaveValue(60)
    // Once focus leaves the list, the rows sort.
    fireEvent.blur(start, { relatedTarget: document.body })
    expect(screen.getByTestId('analysis-bands-start-0')).toHaveValue(98)
    expect(screen.getByTestId('analysis-bands-weight-0')).toHaveValue(60)
  })

  it('a saved value that comes back as typed keeps the rows where they are', async () => {
    api.getOrgSettings.mockResolvedValue({ analysis_bands: orgBands() })
    const saved = vi.fn()
    // The settings editor: it saves, then hands the saved value back.
    function Saving() {
      const [value, setValue] = useState<AnalysisBandsSetup | null>(own)
      return <AnalysisBandsSettings value={value} onChange={v => { saved(v); setValue(v) }} disabled={false} />
    }
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Saving /></QueryClientProvider>)
    const start = screen.getByTestId('analysis-bands-start-1')
    fireEvent.change(start, { target: { value: '98' } })
    fireEvent.keyDown(start, { key: 'Enter' })
    expect(saved).toHaveBeenLastCalledWith({ ...own, fuzzy: [{ min: 98, weight_pct: 60 }, { min: 95, weight_pct: 25 }] })
    expect(screen.getByTestId('analysis-bands-start-1')).toHaveValue(98)
    expect(screen.getByTestId('analysis-bands-weight-1')).toHaveValue(60)
  })

  it('a saved value that comes back while another field is being typed keeps what is typed', async () => {
    api.getOrgSettings.mockResolvedValue({ analysis_bands: orgBands() })
    const onChange = vi.fn()
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const card = (value: AnalysisBandsSetup) => (
      <QueryClientProvider client={client}>
        <AnalysisBandsSettings value={value} onChange={onChange} disabled={false} />
      </QueryClientProvider>
    )
    const { rerender } = render(card(own))
    const start = screen.getByTestId('analysis-bands-start-0')
    fireEvent.change(start, { target: { value: '92' } })
    fireEvent.keyDown(start, { key: 'Enter' })
    const firstSave = onChange.mock.lastCall![0] as AnalysisBandsSetup
    const newWeight = screen.getByTestId('analysis-bands-weight-new')
    fireEvent.change(newWeight, { target: { value: '30' } })
    // The first save comes back from the server only now.
    rerender(card(firstSave))
    expect(screen.getByTestId('analysis-bands-weight-new')).toHaveValue(30)
    fireEvent.keyDown(screen.getByTestId('analysis-bands-weight-new'), { key: 'Enter' })
    expect(onChange).toHaveBeenLastCalledWith({ ...firstSave, new: 30 })
  })

  it('a new value fills the fields when nothing is typed', async () => {
    api.getOrgSettings.mockResolvedValue({ analysis_bands: orgBands() })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const card = (value: AnalysisBandsSetup) => (
      <QueryClientProvider client={client}>
        <AnalysisBandsSettings value={value} onChange={vi.fn()} disabled={false} />
      </QueryClientProvider>
    )
    const { rerender } = render(card(own))
    rerender(card({ ...own, new: 40 }))
    expect(screen.getByTestId('analysis-bands-weight-new')).toHaveValue(40)
  })

  it('a weight that cannot be saved says why and saves nothing', async () => {
    const onChange = renderCard(own)
    const weight = screen.getByTestId('analysis-bands-weight-qe')
    fireEvent.change(weight, { target: { value: '150' } })
    fireEvent.blur(weight)
    expect(screen.getByRole('alert')).toHaveTextContent('A weight must be a whole number from 0 to 100.')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('removing a band saves at once; the last one cannot be removed; selecting Default follows again', async () => {
    const onChange = renderCard(own)
    fireEvent.click(screen.getByTestId('analysis-bands-remove-0'))
    expect(onChange).toHaveBeenLastCalledWith({ ...own, fuzzy: [{ min: 75, weight_pct: 60 }] })
    expect(screen.getByTestId('analysis-bands-remove-0')).toBeDisabled()
    fireEvent.click(screen.getByTestId('analysis-mode-default'))
    expect(onChange).toHaveBeenLastCalledWith(null)
  })
})
