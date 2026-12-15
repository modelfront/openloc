import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { TMImportConflict } from '@/api/tm-conflicts'
import { menuItem } from '@/test/menu'
import { TMConflictReviewDialog } from './TMConflictReviewDialog'

const listTMConflicts = vi.fn()
const resolveTMConflict = vi.fn()
const resolveAllTMConflicts = vi.fn()
const downloadTMConflicts = vi.fn()
vi.mock('@/api/tm-conflicts', async () => {
  const actual = await vi.importActual<typeof import('@/api/tm-conflicts')>('@/api/tm-conflicts')
  return {
    ...actual,
    listTMConflicts: (...args: unknown[]) => listTMConflicts(...args),
    resolveTMConflict: (...args: unknown[]) => resolveTMConflict(...args),
    resolveAllTMConflicts: (...args: unknown[]) => resolveAllTMConflicts(...args),
    downloadTMConflicts: (...args: unknown[]) => downloadTMConflicts(...args),
  }
})

function conflict(id: number, over: Partial<TMImportConflict> = {}): TMImportConflict {
  return {
    id, import_id: 9, file_name: 'vendor.tmx', position: id, unit_id: `tu-${id}`,
    source_language: 'en', target_language: 'de', source_text: `Source ${id}`, source_rich_text: '',
    existing: { text: `Alt ${id}`, rich_text: '', date: '2026-06-01T10:00:00Z', by: 'Anna' },
    incoming: { text: `Neu ${id}`, rich_text: '', date: null, by: 'vendor' },
    ...over,
  }
}

function renderDialog(onClose: () => void = () => {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <TMConflictReviewDialog tmId={7} open onClose={onClose} />
    </QueryClientProvider>,
  )
}

const EMPTY = { data: [], cursor: 0, has_more: false, total: 0 }

const rowOf = async (text: string) => {
  const row = (await screen.findAllByTestId('tm-conflict-row')).find(r => r.textContent?.includes(text))
  if (!row) throw new Error(`no row with ${text}`)
  return within(row)
}

beforeEach(() => {
  listTMConflicts.mockReset()
  listTMConflicts.mockResolvedValue({ data: [conflict(1), conflict(2), conflict(3, { existing: null })], cursor: 3, has_more: false, total: 3 })
  resolveTMConflict.mockReset()
  resolveTMConflict.mockResolvedValue(1)
  resolveAllTMConflicts.mockReset()
  resolveAllTMConflicts.mockResolvedValue(3)
  downloadTMConflicts.mockReset()
  downloadTMConflicts.mockResolvedValue(undefined)
})
afterEach(cleanup)

describe('TMConflictReviewDialog', () => {
  it('shows each conflict with both translations, who changed them and when', async () => {
    renderDialog()
    const first = await rowOf('Source 1')
    expect(listTMConflicts).toHaveBeenCalledWith(7, 0, 50)
    expect(first.getByTestId('tm-conflict-existing')).toHaveTextContent('Alt 1')
    expect(first.getByTestId('tm-conflict-existing')).toHaveTextContent('Anna')
    expect(first.getByTestId('tm-conflict-incoming')).toHaveTextContent('Neu 1')
    expect(first.getByTestId('tm-conflict-incoming')).toHaveTextContent('No date · vendor')
    expect(screen.getByTestId('tm-conflicts-total')).toHaveTextContent('3 conflicts wait for a decision')
    // An entry deleted since the import is said to be gone.
    expect((await rowOf('Source 3')).getByTestId('tm-conflict-existing')).toHaveTextContent('The entry is gone.')
  })

  it('decides one row from its menu', async () => {
    renderDialog()
    const second = await rowOf('Source 2')
    await userEvent.click(second.getByTestId('tm-conflict-decide'))
    await userEvent.click(await menuItem('tm-conflict-decide-take_incoming'))
    await vi.waitFor(() => expect(resolveTMConflict).toHaveBeenCalledWith(7, 'take_incoming', 2))
  })

  it('decides every waiting conflict after a confirmation, loaded or not', async () => {
    renderDialog()
    await rowOf('Source 1')
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all'))
    await userEvent.click(await menuItem('tm-conflicts-decide-all-keep_existing'))
    expect(screen.getByText('Keep the existing entry for all 3 conflicts?')).toBeInTheDocument()
    expect(resolveAllTMConflicts).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all-confirm'))
    await vi.waitFor(() => expect(resolveAllTMConflicts).toHaveBeenCalledWith(7, 'keep_existing'))
  })

  it('reloads the list when deciding all fails part way, as earlier calls stay decided', async () => {
    resolveAllTMConflicts.mockRejectedValue(new Error('network'))
    renderDialog()
    await rowOf('Source 1')
    expect(listTMConflicts).toHaveBeenCalledTimes(1)
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all'))
    await userEvent.click(await menuItem('tm-conflicts-decide-all-take_incoming'))
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all-confirm'))
    await vi.waitFor(() => expect(listTMConflicts).toHaveBeenCalledTimes(2))
  })

  it('downloads the held conflicts as CSV or TMX', async () => {
    renderDialog()
    await rowOf('Source 1')
    await userEvent.click(screen.getByTestId('tm-conflicts-download'))
    await userEvent.click(await menuItem('tm-conflicts-download-tmx'))
    await vi.waitFor(() => expect(downloadTMConflicts).toHaveBeenCalledWith(7, 'tmx'))
  })

  it('closes once the last conflict is decided', async () => {
    const onClose = vi.fn()
    listTMConflicts.mockResolvedValueOnce({ data: [conflict(1)], cursor: 1, has_more: false, total: 1 })
    listTMConflicts.mockResolvedValue(EMPTY)
    renderDialog(onClose)
    await userEvent.click((await rowOf('Source 1')).getByTestId('tm-conflict-decide'))
    await userEvent.click(await menuItem('tm-conflict-decide-keep_both'))
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(listTMConflicts).toHaveBeenCalledTimes(2)
  })

  it('closes after deciding all once the reloaded list is empty', async () => {
    const onClose = vi.fn()
    listTMConflicts.mockResolvedValueOnce({ data: [conflict(1), conflict(2)], cursor: 2, has_more: false, total: 2 })
    listTMConflicts.mockResolvedValue(EMPTY)
    renderDialog(onClose)
    await rowOf('Source 1')
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all'))
    await userEvent.click(await menuItem('tm-conflicts-decide-all-keep_existing'))
    await userEvent.click(screen.getByTestId('tm-conflicts-decide-all-confirm'))
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  })

  it('stays open while other conflicts still wait', async () => {
    const onClose = vi.fn()
    listTMConflicts.mockResolvedValueOnce({ data: [conflict(1), conflict(2)], cursor: 2, has_more: false, total: 2 })
    listTMConflicts.mockResolvedValue({ data: [conflict(2)], cursor: 1, has_more: false, total: 1 })
    renderDialog(onClose)
    await userEvent.click((await rowOf('Source 1')).getByTestId('tm-conflict-decide'))
    await userEvent.click(await menuItem('tm-conflict-decide-keep_both'))
    await vi.waitFor(() => expect(screen.getByTestId('tm-conflicts-total')).toHaveTextContent('1 conflict waits for a decision'))
    expect(onClose).not.toHaveBeenCalled()
  })

  it('stays open when an import held a new conflict while the last one was decided', async () => {
    const onClose = vi.fn()
    listTMConflicts.mockResolvedValueOnce({ data: [conflict(1)], cursor: 1, has_more: false, total: 1 })
    listTMConflicts.mockResolvedValue({ data: [conflict(4)], cursor: 4, has_more: false, total: 1 })
    renderDialog(onClose)
    await userEvent.click((await rowOf('Source 1')).getByTestId('tm-conflict-decide'))
    await userEvent.click(await menuItem('tm-conflict-decide-keep_both'))
    await rowOf('Source 4')
    expect(screen.queryByText('Source 1')).toBeNull()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('says so when no conflict waits, and stays open', async () => {
    const onClose = vi.fn()
    listTMConflicts.mockResolvedValue(EMPTY)
    renderDialog(onClose)
    expect(await screen.findByText('No conflicts wait for a decision.')).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
  })
})
