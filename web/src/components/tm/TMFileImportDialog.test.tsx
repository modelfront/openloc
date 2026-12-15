import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactElement } from 'react'

import { TMFileImportDialog } from './TMFileImportDialog'

const previewTMXliffImport = vi.fn()
vi.mock('@/api/tms', () => ({
  previewTMXliffImport: (...args: unknown[]) => previewTMXliffImport(...args),
}))

const file = new File(['<xliff/>'], 'done.sdlxliff')

function renderDialog(ui: ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrap = (el: ReactElement) => <QueryClientProvider client={qc}>{el}</QueryClientProvider>
  const view = render(wrap(ui))
  return {
    ...view,
    rerender: (el: ReactElement) => view.rerender(wrap(el)),
    /** Waits until the dialog has the count's answer: 'success' or 'error'. */
    previewSettled: (status: 'success' | 'error') =>
      waitFor(() => expect(qc.getQueryCache().getAll().map(q => q.state.status)).toEqual([status])),
  }
}

beforeEach(() => {
  previewTMXliffImport.mockReset()
  previewTMXliffImport.mockResolvedValue({ units: 10, locked: 0 })
})
afterEach(cleanup)

describe('TMFileImportDialog', () => {
  it('imports the confirmed units unless the user picks all', async () => {
    const onImport = vi.fn()
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    expect(screen.getByText(/done\.sdlxliff/)).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'confirmed', includeLocked: false, onConflict: 'newest' })
  })

  it('imports every unit with a translation once All is picked', async () => {
    const onImport = vi.fn()
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    expect(screen.getByTestId('tm-xliff-units-help')).toHaveTextContent(/approvals are left out/)
    await userEvent.click(screen.getByTestId('tm-xliff-units-all'))
    expect(screen.getByTestId('tm-xliff-units-help')).toHaveTextContent(/drafts and unreviewed ones included/)
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'all', includeLocked: false, onConflict: 'newest' })
  })

  it('starts every new file at the defaults, whatever the last one used', async () => {
    previewTMXliffImport.mockResolvedValue({ units: 10, locked: 4 })
    const onImport = vi.fn()
    const { rerender } = renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    await userEvent.click(screen.getByTestId('tm-xliff-units-all'))
    await userEvent.click(await screen.findByTestId('tm-xliff-include-locked'))
    rerender(<TMFileImportDialog tmId={7} file={null} onCancel={() => {}} onImport={onImport} />)
    const next = new File(['<xliff/>'], 'next.xlf')
    rerender(<TMFileImportDialog tmId={7} file={next} onCancel={() => {}} onImport={onImport} />)
    expect(await screen.findByTestId('tm-xliff-include-locked')).not.toBeChecked()
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(next, { units: 'confirmed', includeLocked: false, onConflict: 'newest' })
  })

  it('offers the locked units of the file, with their count, and takes them when ticked', async () => {
    previewTMXliffImport.mockResolvedValue({ units: 2423, locked: 2273 })
    const onImport = vi.fn()
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    const box = await screen.findByTestId('tm-xliff-include-locked')
    expect(previewTMXliffImport).toHaveBeenCalledWith(7, file)
    expect(box).not.toBeChecked()
    expect(screen.getByText(/2,273 of the file's 2,423 units are locked/)).toBeInTheDocument()
    await userEvent.click(box)
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'confirmed', includeLocked: true, onConflict: 'newest' })
  })

  it('names one locked unit in the singular', async () => {
    previewTMXliffImport.mockResolvedValue({ units: 5, locked: 1 })
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={() => {}} />)
    await screen.findByTestId('tm-xliff-include-locked')
    expect(screen.getByText('1 of the file\'s 5 units is locked (translate="no"). It is left out unless you include it.')).toBeInTheDocument()
  })

  it('names a one-unit file in the singular', async () => {
    previewTMXliffImport.mockResolvedValue({ units: 1, locked: 1 })
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={() => {}} />)
    await screen.findByTestId('tm-xliff-include-locked')
    expect(screen.getByText(/1 of the file's 1 unit is locked/)).toBeInTheDocument()
  })

  it('shows no locked-units choice for a file without locked units', async () => {
    previewTMXliffImport.mockResolvedValue({ units: 10, locked: 0 })
    const onImport = vi.fn()
    const { previewSettled } = renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    await previewSettled('success')
    expect(screen.queryByTestId('tm-xliff-include-locked')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'confirmed', includeLocked: false, onConflict: 'newest' })
  })

  it('shows no locked-units choice for a file the count fails for, and still imports it', async () => {
    previewTMXliffImport.mockRejectedValue(new Error('invalid XLIFF file'))
    const onImport = vi.fn()
    const { previewSettled } = renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    await previewSettled('error')
    expect(screen.queryByTestId('tm-xliff-include-locked')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'confirmed', includeLocked: false, onConflict: 'newest' })
  })

  it('is wide enough for both options', () => {
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={() => {}} />)
    expect(screen.getByRole('alertdialog').className).toContain('sm:max-w-lg')
  })

  it('cancels without importing', async () => {
    const onImport = vi.fn()
    const onCancel = vi.fn()
    renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={onCancel} onImport={onImport} />)
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalled()
    expect(onImport).not.toHaveBeenCalled()
  })

  it('asks only the conflict choice for a TMX file, and sends it', async () => {
    const tmx = new File(['<tmx/>'], 'memory.tmx')
    const onImport = vi.fn()
    renderDialog(<TMFileImportDialog tmId={7} file={tmx} onCancel={() => {}} onImport={onImport} />)
    expect(screen.getByText('Import TMX')).toBeInTheDocument()
    expect(screen.queryByTestId('tm-xliff-units')).not.toBeInTheDocument()
    expect(previewTMXliffImport).not.toHaveBeenCalled()
    expect(screen.getByTestId('tm-import-on-conflict-newest')).toHaveAttribute('aria-checked', 'true')
    expect(screen.getByTestId('tm-import-on-conflict-help')).toHaveTextContent('A unit without a date replaces the entry.')
    await userEvent.click(screen.getByTestId('tm-import-on-conflict-review'))
    expect(screen.getByTestId('tm-import-on-conflict-help')).toHaveTextContent('The unit waits until a person picks one translation in Review conflicts.')
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(tmx, { onConflict: 'review' })
  })

  it('sends the conflict choice of an XLIFF file with its units, and starts the next file at newest', async () => {
    const onImport = vi.fn()
    const { rerender } = renderDialog(<TMFileImportDialog tmId={7} file={file} onCancel={() => {}} onImport={onImport} />)
    await userEvent.click(screen.getByTestId('tm-import-on-conflict-both'))
    await userEvent.click(screen.getByTestId('tm-file-import-confirm'))
    expect(onImport).toHaveBeenCalledWith(file, { units: 'confirmed', includeLocked: false, onConflict: 'both' })
    rerender(<TMFileImportDialog tmId={7} file={null} onCancel={() => {}} onImport={onImport} />)
    const next = new File(['<xliff/>'], 'next.xlf')
    rerender(<TMFileImportDialog tmId={7} file={next} onCancel={() => {}} onImport={onImport} />)
    expect(screen.getByTestId('tm-import-on-conflict-newest')).toHaveAttribute('aria-checked', 'true')
  })
})
