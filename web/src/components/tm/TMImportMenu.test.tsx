import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { TMImport } from '@/api/tms'

import { TMImportMenu } from './TMImportMenu'
import { menuItem } from '@/test/menu'

const listTMImports = vi.fn()
vi.mock('@/api', () => ({
  listTMImports: (...args: unknown[]) => listTMImports(...args),
}))

function imp(over: Partial<TMImport>): TMImport {
  return {
    id: 1, tm_id: 70, tenant_id: 1, file_name: 'website-strings.mqxliff', status: 'completed',
    total_units: 1200, imported: 1150, skipped: 50, breakdown: {}, on_conflict: 'newest', error_message: null,
    created_at: '2026-11-30T10:00:00Z', updated_at: '2026-11-30T10:00:05Z',
    ...over,
  }
}

function renderMenu(props: Partial<Parameters<typeof TMImportMenu>[0]> = {}) {
  const onImportFile = vi.fn()
  const onShowHistory = vi.fn()
  const onReviewConflicts = vi.fn()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <TMImportMenu tmId={70} importing={false} onImportFile={onImportFile} onShowHistory={onShowHistory}
        conflicts={0} onReviewConflicts={onReviewConflicts} {...props} />
    </QueryClientProvider>,
  )
  return { onImportFile, onShowHistory, onReviewConflicts }
}

beforeEach(() => {
  listTMImports.mockReset()
  listTMImports.mockResolvedValue([])
})
afterEach(cleanup)

describe('TMImportMenu', () => {
  it('opens the file picker from its first option', async () => {
    const { onImportFile, onShowHistory } = renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const file = await menuItem('tm-import-file')
    expect(file).toHaveTextContent('Import a file…TMX, XLIFF, Excel or CSV')
    await userEvent.click(file)
    expect(onImportFile).toHaveBeenCalledTimes(1)
    expect(onShowHistory).not.toHaveBeenCalled()
  })

  it('opens the import history, which names the latest import', async () => {
    listTMImports.mockResolvedValue([imp({}), imp({ id: 2, file_name: 'older.tmx' })])
    const { onImportFile, onShowHistory } = renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const history = await menuItem('tm-import-history-item')
    await vi.waitFor(() => expect(history).toHaveTextContent('Last: website-strings.mqxliff, 1,150 of 1,200 units imported'))
    expect(listTMImports).toHaveBeenCalledWith(70)
    await userEvent.click(history)
    expect(onShowHistory).toHaveBeenCalledTimes(1)
    expect(onImportFile).not.toHaveBeenCalled()
  })

  it('names a one-unit file in the singular', async () => {
    listTMImports.mockResolvedValue([imp({ file_name: 'one.tmx', total_units: 1, imported: 1, skipped: 0 })])
    renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const history = await menuItem('tm-import-history-item')
    await vi.waitFor(() => expect(history).toHaveTextContent('Last: one.tmx, 1 of 1 unit imported'))
  })

  it('says so when the TM has no import, or the latest one failed', async () => {
    renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    expect(await menuItem('tm-import-history-item')).toHaveTextContent('Import historyNo imports yet')
    cleanup()

    listTMImports.mockResolvedValue([imp({ status: 'failed', file_name: 'broken.tmx' })])
    renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const history = await menuItem('tm-import-history-item')
    await vi.waitFor(() => expect(history).toHaveTextContent('Last: broken.tmx, failed'))
  })

  it('names a running import as in progress', async () => {
    listTMImports.mockResolvedValue([imp({ id: 3, status: 'processing', file_name: 'new.tmx' }), imp({})])
    renderMenu({ importing: true })
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const history = await menuItem('tm-import-history-item')
    await vi.waitFor(() => expect(history).toHaveTextContent('Last: new.tmx, in progress'))
  })

  it('names an import that waits to start as waiting', async () => {
    listTMImports.mockResolvedValue([imp({ id: 3, status: 'pending', file_name: 'new.tmx' }), imp({})])
    renderMenu({ importing: true })
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const history = await menuItem('tm-import-history-item')
    await vi.waitFor(() => expect(history).toHaveTextContent('Last: new.tmx, waiting'))
  })

  it('keeps the history open to reach while an import runs, but takes no second file', async () => {
    const { onImportFile, onShowHistory } = renderMenu({ importing: true })
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const file = await menuItem('tm-import-file')
    expect(file).toHaveAttribute('data-disabled')
    expect(file).toHaveTextContent('Another import has not finished')
    await userEvent.click(file)
    expect(onImportFile).not.toHaveBeenCalled()
    await userEvent.click(await menuItem('tm-import-history-item'))
    expect(onShowHistory).toHaveBeenCalledTimes(1)
  })

  it('offers the review of held conflicts, with their count, only while any wait', async () => {
    const { onReviewConflicts } = renderMenu({ conflicts: 3 })
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    const item = await menuItem('tm-import-conflicts-item')
    expect(item).toHaveTextContent('Review conflicts3 units wait for a decision')
    await userEvent.click(item)
    expect(onReviewConflicts).toHaveBeenCalledTimes(1)
    cleanup()
    renderMenu()
    await userEvent.click(screen.getByTestId('tm-import-btn'))
    await menuItem('tm-import-file')
    expect(screen.queryByTestId('tm-import-conflicts-item')).toBeNull()
  })
})
