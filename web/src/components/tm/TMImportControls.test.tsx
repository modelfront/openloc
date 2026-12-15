import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    listTMImports: vi.fn().mockResolvedValue([]),
    listLanguages: vi.fn().mockResolvedValue([
      { code: 'en', name: 'English' }, { code: 'de', name: 'German' }, { code: 'fr', name: 'French' },
    ]),
  }
})
vi.mock('@/api/tm-conflicts', () => ({
  listTMConflicts: vi.fn().mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 }),
}))
vi.mock('@/api/tms', async () => {
  const actual = await vi.importActual<typeof import('@/api/tms')>('@/api/tms')
  return { ...actual, previewTMSheetImport: vi.fn() }
})
import { previewTMSheetImport, type TMSheetPreview } from '@/api/tms'
import type { useTMImport } from '@/hooks/useTMImport'
import { TMImportControls } from './TMImportControls'

const preview: TMSheetPreview = {
  format: 'csv',
  sheets: [{
    name: '',
    columns: [{ letter: 'A', title: 'English' }, { letter: 'B', title: 'German' }, { letter: 'C', title: 'French' }],
    rows: [['English', 'German', 'French'], ['car', 'Auto', 'voiture']],
    more_columns: false,
    suggested: {
      header_row: true, columns: [
        { column: 'A', field: 'source', language: 'en' },
        { column: 'B', field: 'target', language: 'de' },
      ],
    },
  }],
}

function renderControls(started = true) {
  const tmImport: ReturnType<typeof useTMImport> = {
    activeImport: null,
    uploadProgress: null,
    finishedId: null,
    clearFinished: vi.fn(),
    reviewOpen: false,
    openReview: vi.fn(),
    closeReview: vi.fn(),
    start: vi.fn().mockResolvedValue(started),
    cancelUpload: vi.fn(),
  }
  function Harness() {
    const [qc] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
    return (
      <QueryClientProvider client={qc}>
        <TMImportControls tmId={7} sourceLanguage="en" tmImport={tmImport} />
      </QueryClientProvider>
    )
  }
  render(<Harness />)
  return tmImport
}

const pick = (name: string) => userEvent.upload(screen.getByTestId('tm-import-input'), new File(['x'], name))

describe('TMImportControls', () => {
  beforeEach(() => {
    vi.mocked(previewTMSheetImport).mockReset().mockResolvedValue(preview)
  })

  it('maps the columns of a CSV, then imports it with the mapping', async () => {
    const user = userEvent.setup()
    const tmImport = renderControls()
    await pick('devices.csv')

    const dialog = await screen.findByTestId('tm-sheet-import-mapping')
    expect(previewTMSheetImport).toHaveBeenCalledWith(7, expect.objectContaining({ name: 'devices.csv' }))
    expect(dialog).toHaveTextContent('Each filled target cell becomes one TM entry.')
    // A TM column holds the source, a target or nothing, and has no separator.
    const options = within(screen.getByTestId('tm-sheet-import-field-C')).getAllByRole('option').map(o => o.textContent).filter(t => t !== 'Select…')
    expect(options).toEqual(['Ignore', 'Source', 'Target'])
    expect(screen.queryByTestId('tm-sheet-import-separator')).toBeNull()

    await user.selectOptions(screen.getByTestId('tm-sheet-import-field-C'), 'target')
    await user.selectOptions(await screen.findByTestId('tm-sheet-import-language-C'), 'fr')
    await user.click(screen.getByTestId('tm-sheet-import-submit'))
    expect(tmImport.start).toHaveBeenCalledWith(expect.objectContaining({ name: 'devices.csv' }), {
      mapping: {
        header_row: true,
        columns: [
          { column: 'A', field: 'source', language: 'en' },
          { column: 'B', field: 'target', language: 'de' },
          { column: 'C', field: 'target', language: 'fr' },
        ],
      },
      onConflict: 'newest',
    })
    await waitFor(() => expect(screen.queryByTestId('tm-sheet-import-mapping')).toBeNull())
  })

  it('names what is missing in TM words', async () => {
    const user = userEvent.setup()
    renderControls()
    await pick('devices.xlsx')
    await screen.findByTestId('tm-sheet-import-mapping')

    await user.selectOptions(screen.getByTestId('tm-sheet-import-field-B'), 'ignore')
    expect(screen.getByTestId('tm-sheet-import-problem')).toHaveTextContent('Choose at least one column that holds a translation.')
    await user.selectOptions(screen.getByTestId('tm-sheet-import-field-A'), 'ignore')
    expect(screen.getByTestId('tm-sheet-import-problem')).toHaveTextContent('Choose the column that holds the source text.')
    // A column made the source takes the TM's source language.
    await user.selectOptions(screen.getByTestId('tm-sheet-import-field-C'), 'source')
    expect(await screen.findByTestId('tm-sheet-import-language-C')).toHaveValue('en')
  })

  it('keeps the choices when the server refuses the file', async () => {
    const user = userEvent.setup()
    const tmImport = renderControls(false)
    await pick('devices.csv')
    await user.click(await screen.findByTestId('tm-sheet-import-submit'))
    expect(tmImport.start).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('tm-sheet-import-mapping')).toBeInTheDocument()
    expect(screen.getByTestId('tm-sheet-import-field-B')).toHaveValue('target')
  })

  it('asks what a conflict does for a TMX file, then imports it with that choice', async () => {
    const user = userEvent.setup()
    const tmImport = renderControls()
    await pick('memory.tmx')
    expect(tmImport.start).not.toHaveBeenCalled()
    await user.click(await screen.findByTestId('tm-import-on-conflict-existing'))
    await user.click(screen.getByTestId('tm-file-import-confirm'))
    expect(tmImport.start).toHaveBeenCalledWith(expect.objectContaining({ name: 'memory.tmx' }), { onConflict: 'existing' })
    expect(previewTMSheetImport).not.toHaveBeenCalled()
    expect(screen.queryByTestId('tm-sheet-import-mapping')).toBeNull()
  })

  it('asks what a conflict does for a CSV, and starts each sheet at newest', async () => {
    const user = userEvent.setup()
    const tmImport = renderControls()
    await pick('devices.csv')
    await screen.findByTestId('tm-sheet-import-mapping')
    expect(screen.getByTestId('tm-import-on-conflict-newest')).toHaveAttribute('aria-checked', 'true')
    await user.click(screen.getByTestId('tm-import-on-conflict-review'))
    await user.click(screen.getByTestId('tm-sheet-import-submit'))
    expect(tmImport.start).toHaveBeenCalledWith(expect.objectContaining({ name: 'devices.csv' }), expect.objectContaining({ onConflict: 'review' }))
    await waitFor(() => expect(screen.queryByTestId('tm-sheet-import-mapping')).toBeNull())
    await pick('other.csv')
    await screen.findByTestId('tm-sheet-import-mapping')
    expect(screen.getByTestId('tm-import-on-conflict-newest')).toHaveAttribute('aria-checked', 'true')
  })
})
