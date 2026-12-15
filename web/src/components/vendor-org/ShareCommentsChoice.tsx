// A vendor's delivery: the choice to share the vendor's open internal comment
// threads of the delivered jobs with the client. Off unless ticked, since
// sharing cannot be undone. Renders nothing while the jobs have no such thread.

import { useQuery } from '@tanstack/react-query'

import { getVendorInternalThreads } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { CheckboxField } from '@/components/ui/checkbox-field'

export function ShareCommentsChoice({ jobIds, clientName, checked, onChange }: {
  /** The jobs being delivered. */
  jobIds: number[]
  clientName: string
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  // Read on every opening: a thread may have been written or shared since.
  const { data } = useQuery({
    queryKey: queryKeys.vendorWork.internalThreads(jobIds),
    queryFn: () => getVendorInternalThreads(jobIds),
    enabled: jobIds.length > 0,
    staleTime: 0,
  })
  const threads = (data ?? []).reduce((sum, row) => sum + row.open_threads, 0)
  if (threads === 0) return null
  return (
    <CheckboxField
      checked={checked}
      onChange={onChange}
      label={`Share ${threads} internal comment ${threads === 1 ? 'thread' : 'threads'} with ${clientName}`}
      description="The open threads only your organization reads. Sharing cannot be undone."
      data-testid="share-comments"
    />
  )
}
