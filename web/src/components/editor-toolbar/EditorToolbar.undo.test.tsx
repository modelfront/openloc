// Undo of a Replace all in the Find and replace strip, through the real sonner
// store, not a mock: sonner merges an update into the toast with the same id,
// so what an update leaves out stays on screen.

import type { ReactNode } from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { Toaster } from 'sonner'
import type { ChangedSegment } from '../../lib/bulk-undo'
import {
  NONE_SKIPPED, renderToolbar, replaceField, btn, search, openStrip, attachStripTarget, detachStripTarget,
  type HarnessProps,
} from '../../test/editor-toolbar'

const mockFindReplace = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  findReplace: (...args: unknown[]) => mockFindReplace(...args),
}))

const seg = (id: number): ChangedSegment => ({ translation_id: id, text: `before ${id}`, rich_text: null, updated_at: '2026-11-04T10:00:00Z' })
const replaced = (fileId: number, changed: ChangedSegment[]) =>
  ({ ...NONE_SKIPPED, replaced: changed.length, segments: changed.length, changed, fileId })

const renderUndo = (props: HarnessProps) => renderToolbar(props, (ui: ReactNode) => <>{ui}<Toaster /></>)

async function replaceAll(user: UserEvent) {
  await search(user, 'old')
  await user.type(replaceField(), 'new')
  await user.click(btn('Replace all'))
}

beforeEach(() => {
  mockFindReplace.mockReset()
  attachStripTarget()
})

afterEach(detachStripTarget)

describe('Undo of a Replace all', () => {
  it('remembers what it changed in each file and offers Undo in its toast', async () => {
    mockFindReplace.mockResolvedValueOnce(replaced(7, [seg(1), seg(2)])).mockResolvedValueOnce(replaced(8, [seg(3)]))
    const onReplacedAll = vi.fn()
    const onUndoReplaceAll = vi.fn()
    const user = userEvent.setup()
    renderUndo({ findProps: { jobs: { jobIds: [42, 43], jobOf: () => undefined }, onReplacedAll, onUndoReplaceAll } })

    await replaceAll(user)

    await waitFor(() => expect(onReplacedAll).toHaveBeenCalledWith([
      { jobId: 42, fileId: 7, segments: [seg(1), seg(2)] },
      { jobId: 43, fileId: 8, segments: [seg(3)] },
    ]))
    // A plain click: sonner's swipe handler takes pointer capture on
    // pointerdown, which jsdom lacks.
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(onUndoReplaceAll).toHaveBeenCalledTimes(1)
  })

  it('takes the last run\'s Undo off screen when the next Replace all changes nothing', async () => {
    mockFindReplace.mockResolvedValueOnce(replaced(7, [seg(1)])).mockResolvedValueOnce(replaced(7, []))
    const onReplacedAll = vi.fn()
    const user = userEvent.setup()
    renderUndo({ findProps: { onReplacedAll, onUndoReplaceAll: vi.fn() } })

    await replaceAll(user)
    expect(await screen.findByRole('button', { name: 'Undo' })).toBeInTheDocument()

    await user.click(btn('Replace all'))
    await screen.findByText(/Replaced 0 occurrences/)
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull())
    expect(onReplacedAll).toHaveBeenLastCalledWith([])
  })
})

describe('Undo last Replace all in the strip', () => {
  const undoButton = () => screen.queryByTestId('find-undo-replace-all')

  it('puts the last Replace all back', async () => {
    const onUndoReplaceAll = vi.fn()
    const user = userEvent.setup()
    renderUndo({ findProps: { onUndoReplaceAll, undoCount: 3 } })
    await openStrip(user)

    await user.click(btn('Undo last Replace all (3 segments)'))

    expect(onUndoReplaceAll).toHaveBeenCalledTimes(1)
  })

  it('is not offered with nothing to undo, or on a read-only task', async () => {
    const user = userEvent.setup()
    const { rerender } = renderUndo({ findProps: { onUndoReplaceAll: vi.fn(), undoCount: 0 } })
    await openStrip(user)
    expect(undoButton()).toBeNull()

    rerender({ findProps: { onUndoReplaceAll: vi.fn(), undoCount: 3, readOnly: true } })
    expect(undoButton()).toBeNull()
  })

  // Undo uses no search, so a search that turns Replace all off leaves it on.
  it('stays on while a regex search turns Replace all off', async () => {
    const user = userEvent.setup()
    renderUndo({ initial: { useRegex: true }, findProps: { onUndoReplaceAll: vi.fn(), undoCount: 2 } })
    await openStrip(user)

    expect(btn('Replace all')).toBeDisabled()
    expect(btn('Undo last Replace all (2 segments)')).toBeEnabled()
  })
})
