import { useCallback } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { queryKeys } from '@/lib/query-keys'
import { nextToConfirm, type EditorIndexData } from '@/lib/editor-index'
import type { EditorId } from '@/lib/editor-scope'

/**
 * Ctrl+Enter's move: opens, through `openRow`, the row after position `from`
 * in `order` (the grid order the confirming row saw) that awaits a confirm.
 * The statuses come from the index cache when the move runs, not from the
 * last render: the confirm and its propagation patch the cache just before,
 * and the grid re-renders only after. With no other row to confirm it stays,
 * and a message says so; under a filter, only for the rows the grid shows.
 */
export function useGoToNextToConfirm(editorId: EditorId, openRow: (idx: number) => unknown) {
  const queryClient = useQueryClient()
  return useCallback((order: readonly number[], from: number) => {
    const rows = queryClient.getQueryData<EditorIndexData>(queryKeys.job.editorIndex(editorId))?.rows
    if (!rows) return
    const pos = nextToConfirm(rows, order, from)
    if (pos !== null) {
      void openRow(order[pos])
      return
    }
    const filtered = order.length < rows.length
    // One id: repeated presses replace the message instead of stacking it.
    toast.info(filtered ? 'No other segment to confirm in the rows shown.' : 'No other segment to confirm.', { id: 'nothing-to-confirm' })
  }, [queryClient, editorId, openRow])
}
