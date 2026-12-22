// The MadCap Flare project card as a manager sees it: nothing until the files
// are added, then the progress, the files not added and why, and a download
// per target language.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { FlarePackage } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { menuItem } from '@/test/menu'
import { FlarePackageCard } from './FlarePackageCard'

const mockList = vi.fn()
const mockDownload = vi.fn()
const mockRetry = vi.fn()

vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listFlarePackages: (...a: unknown[]) => mockList(...a),
  downloadFlarePackage: (...a: unknown[]) => mockDownload(...a),
  retryFlarePackage: (...a: unknown[]) => mockRetry(...a),
}))

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const pkg = (over: Partial<FlarePackage> = {}): FlarePackage => ({
  id: 5,
  name: 'Printer.flprjzip',
  size_bytes: 1000,
  language: 'en-us',
  created_at: '2026-12-09T10:00:00Z',
  imported_at: '2026-12-09T10:01:00Z',
  file_count: 10,
  tracked_changes: [],
  tracked_changes_count: 0,
  import: { status: 'done', added: 10, failed: 0, total: 10, failures: [] },
  ...over,
})

beforeEach(() => {
  mockList.mockReset()
  mockDownload.mockReset().mockResolvedValue(undefined)
  mockRetry.mockReset()
})
afterEach(cleanup)

function renderCard(locked: string | null = null) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <FlarePackageCard projectId={42} targetLanguages={['de', 'fr']} locked={locked} />
    </QueryClientProvider>,
  )
  return qc
}

/** Waits until the card's list query has its data. */
async function settled(qc: QueryClient) {
  await vi.waitFor(() => expect(qc.getQueryState(queryKeys.flarePackages.byProject(42))?.status).toBe('success'))
}

describe('FlarePackageCard', () => {
  it('shows nothing for a project without one, or before its files are added', async () => {
    mockList.mockResolvedValueOnce([])
    await settled(renderCard())
    expect(screen.queryByTestId('flare-package-card')).toBeNull()
    cleanup()

    mockList.mockResolvedValueOnce([pkg({ imported_at: undefined, import: undefined })])
    await settled(renderCard())
    expect(screen.queryByTestId('flare-package-card')).toBeNull()
  })

  it('downloads the whole project in the target language picked', async () => {
    const p = pkg()
    mockList.mockResolvedValue([p])
    renderCard()
    expect(await screen.findByTestId('flare-package-card')).toHaveTextContent('Printer.flprjzip')
    await userEvent.click(screen.getByTestId('flare-package-download'))
    expect(await menuItem('flare-package-download-fr')).toHaveTextContent('FR')
    await userEvent.click(await menuItem('flare-package-download-de'))
    expect(mockDownload).toHaveBeenCalledWith(42, p, 'de')
  })

  it('shows the progress while files are added, and holds the download', async () => {
    mockList.mockResolvedValue([pkg({ import: { status: 'running', added: 3, failed: 1, total: 10, failures: [] } })])
    renderCard()
    expect(await screen.findByTestId('flare-package-progress')).toHaveTextContent('Adding files: 3 of 10.')
    expect(screen.getByTestId('flare-package-download')).toBeDisabled()
  })

  it('names each file not added, with the reason', async () => {
    mockList.mockResolvedValue([pkg({
      import: { status: 'done', added: 8, failed: 2, total: 10, failures: [
        { name: 'Content/Broken.htm', error: 'The file is not valid XML.' },
        { name: 'Content/Big.htm', error: 'The file is too large.' },
      ] },
    })])
    renderCard()
    const alert = await screen.findByTestId('flare-package-failures')
    expect(alert).toHaveTextContent('2 files could not be added. The download keeps them as uploaded.')
    expect(alert).toHaveTextContent('Content/Broken.htm: The file is not valid XML.')
    expect(alert).toHaveTextContent('Content/Big.htm: The file is too large.')
    expect(screen.queryByTestId('flare-package-progress')).toBeNull()
  })

  it('adds the files again once adding is done', async () => {
    const failures = [{ name: 'Content/Broken.htm', error: 'The file is not valid XML.' }]
    const p = pkg({ import: { status: 'done', added: 9, failed: 1, total: 10, failures } })
    mockList.mockResolvedValue([p])
    mockRetry.mockResolvedValue(pkg({ import: { status: 'queued', added: 0, failed: 0, total: 1, failures: [] } }))
    renderCard()
    await userEvent.click(await screen.findByTestId('flare-package-retry'))
    await vi.waitFor(() => expect(mockRetry).toHaveBeenCalledWith(42, 5))
  })

  it('keeps the retry closed while the project takes no new files', async () => {
    const failures = [{ name: 'Content/Broken.htm', error: 'The file is not valid XML.' }]
    mockList.mockResolvedValue([pkg({ import: { status: 'done', added: 9, failed: 1, total: 10, failures } })])
    renderCard('This project is archived and read-only.')
    const button = await screen.findByTestId('flare-package-retry')
    expect(button).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(button)
    expect(mockRetry).not.toHaveBeenCalled()
  })

  it('offers no retry while files are still being added', async () => {
    const failures = [{ name: 'Content/Broken.htm', error: 'The file is not valid XML.' }]
    mockList.mockResolvedValue([pkg({ import: { status: 'running', added: 3, failed: 1, total: 10, failures } })])
    renderCard()
    expect(await screen.findByTestId('flare-package-failures')).toHaveTextContent('Content/Broken.htm')
    expect(screen.queryByTestId('flare-package-retry')).toBeNull()
  })
})
