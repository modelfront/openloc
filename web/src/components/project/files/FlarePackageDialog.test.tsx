// The MadCap Flare project dialog: the zip uploads at once, the dialog shows
// what the server found, and Add starts the import — with the consent to read
// tracked changes as accepted only when a file has them.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'

import type { FlarePackage } from '@/api'
import { ApiError } from '@/api/request'
import { FlarePackageDialog } from './FlarePackageDialog'

const mockUpload = vi.fn()
const mockImport = vi.fn()

vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  uploadFlarePackage: (...a: unknown[]) => mockUpload(...a),
  importFlarePackage: (...a: unknown[]) => mockImport(...a),
}))

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const zip = new File(['PK'], 'Printer.flprjzip')

const pkg = (over: Partial<FlarePackage> = {}): FlarePackage => ({
  id: 5,
  name: 'Printer.flprjzip',
  size_bytes: 2,
  language: 'en-us',
  created_at: '2026-12-09T10:00:00Z',
  file_count: 124,
  tracked_changes: [],
  tracked_changes_count: 0,
  ...over,
})

beforeEach(() => {
  mockUpload.mockReset()
  mockImport.mockReset()
  vi.mocked(toast.error).mockReset()
})
afterEach(cleanup)

function renderDialog(onClose = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <FlarePackageDialog projectId={42} zip={zip} onClose={onClose} />
    </QueryClientProvider>,
  )
  return onClose
}

describe('FlarePackageDialog', () => {
  it('uploads the zip, shows what it holds, and adds the files', async () => {
    let finish: (p: FlarePackage) => void = () => {}
    mockUpload.mockImplementation((_pid: number, _f: File, onProgress: (pct: number) => void) => {
      onProgress(40)
      return { promise: new Promise<FlarePackage>(r => { finish = r }), abort: vi.fn() }
    })
    const p = pkg()
    mockImport.mockResolvedValue({ ...p, imported_at: '2026-12-09T10:01:00Z' })
    const onClose = renderDialog()

    expect(mockUpload).toHaveBeenCalledWith(42, zip, expect.any(Function))
    expect(screen.getByTestId('flare-package-uploading')).toHaveTextContent('Uploading… 40%')
    expect(screen.getByTestId('flare-package-add')).toHaveAttribute('aria-disabled', 'true')

    finish(p)
    const summary = await screen.findByTestId('flare-package-summary')
    expect(summary).toHaveTextContent('124 files')
    expect(summary).toHaveTextContent('en-us')
    expect(screen.queryByTestId('flare-package-tracked-changes')).toBeNull()

    await userEvent.click(screen.getByTestId('flare-package-add'))
    expect(screen.getByTestId('flare-package-add')).toHaveTextContent('Add files')
    await vi.waitFor(() => expect(mockImport).toHaveBeenCalledWith(42, 5, false))
    await vi.waitFor(() => expect(onClose).toHaveBeenCalled())
  })

  it('asks to read tracked changes as accepted, and sends the consent', async () => {
    mockUpload.mockReturnValue({ promise: Promise.resolve(pkg({ tracked_changes: ['Content/Pump.htm'], tracked_changes_count: 1 })), abort: vi.fn() })
    mockImport.mockResolvedValue(pkg())
    renderDialog()

    expect(await screen.findByTestId('flare-package-tracked-changes')).toHaveTextContent('This file has tracked changes.')
    expect(screen.getByTestId('flare-package-tracked-changes')).toHaveTextContent('Content/Pump.htm')
    expect(screen.getByTestId('flare-package-add')).toHaveTextContent('Read as accepted and add files')
    await userEvent.click(screen.getByTestId('flare-package-add'))
    await vi.waitFor(() => expect(mockImport).toHaveBeenCalledWith(42, 5, true))
  })

  it('lists the first files with tracked changes and counts the rest', async () => {
    const names = ['Content/A.htm', 'Content/B.htm']
    mockUpload.mockReturnValue({ promise: Promise.resolve(pkg({ tracked_changes: names, tracked_changes_count: 250 })), abort: vi.fn() })
    renderDialog()

    const list = await screen.findByTestId('flare-package-tracked-changes')
    expect(list).toHaveTextContent('These files have tracked changes.')
    expect(list).toHaveTextContent('Content/B.htm')
    expect(screen.getByTestId('flare-package-tracked-changes-more')).toHaveTextContent('and 248 more')
  })

  it("shows the server's refusal and closes", async () => {
    mockUpload.mockReturnValue({ promise: Promise.reject(new ApiError(400, 'The zip has no MadCap Flare project file (.flprj).')), abort: vi.fn() })
    const onClose = renderDialog()
    await vi.waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(toast.error).toHaveBeenCalledWith('The zip has no MadCap Flare project file (.flprj).')
    expect(mockImport).not.toHaveBeenCalled()
  })

  it('stops the upload when the dialog closes', async () => {
    const abort = vi.fn()
    mockUpload.mockReturnValue({ promise: new Promise(() => {}), abort })
    const onClose = renderDialog()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalled()
    cleanup()
    expect(abort).toHaveBeenCalled()
  })
})
