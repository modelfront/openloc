// A stored XML file's character limit, from its row in the New project
// wizard's file list. Only drafts change it: the file is segmented again.
// Once the project is published its segments sit under jobs, so the file is
// uploaded again instead.

import { useQuery } from '@tanstack/react-query'

import { getXMLLimit, setXMLLimit, type XMLLimit } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { XMLLimitDialog } from './XMLLimitDialog'

interface Props {
  projectId: number
  fileId: number
  fileName: string
  onClose: () => void
}

export function EditXMLLimitDialog({ projectId, fileId, fileName, onClose }: Props) {
  const query = useQuery({
    queryKey: queryKeys.files.xmlLimit(projectId, fileId),
    queryFn: () => getXMLLimit(projectId, fileId),
  })
  const save = useMutationWithToast({
    mutationFn: (limit: XMLLimit) => setXMLLimit(projectId, fileId, limit),
    successMessage: 'Character limit saved',
    errorMessage: 'Failed to save the character limit',
    // The file is segmented again: its segment count changes with it.
    invalidateKeys: [queryKeys.files.byProject(projectId)],
    onSuccess: onClose,
  })

  // The form starts from the data it opens on, so it waits for a read in
  // flight: right after a save the cache still holds the limit before it.
  const fresh = query.isFetching ? undefined : query.data
  if (fresh) {
    return (
      <XMLLimitDialog
        open
        onCancel={onClose}
        fileName={fileName}
        description={fresh.candidates.length > 0
          ? `${fileName} is segmented again when this changes.`
          : `${fileName} has no attribute or tag with whole numbers to read a limit from.`}
        candidates={fresh.candidates}
        initial={fresh.limit}
        pending={save.isPending}
        submitLabel="Save"
        onSubmit={limit => save.mutate(limit)}
      />
    )
  }
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose() }}>
      <DialogContent className="sm:max-w-md" aria-describedby={undefined} data-testid="xml-limit-dialog">
        <DialogHeader>
          <DialogTitle>Character limit</DialogTitle>
        </DialogHeader>
        {query.isFetching ? <LoadingPlaceholder /> : <QueryBoundary query={query} what="character limit">{() => null}</QueryBoundary>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
