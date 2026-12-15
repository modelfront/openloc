import { useQuery } from '@tanstack/react-query'
import { listTMConflicts } from '@/api/tm-conflicts'
import { queryKeys } from '@/lib/query-keys'

/** How many conflicts the TM's imports hold for review; 0 until known. */
export function useTMConflictCount(tmId: number): number {
  const { data } = useQuery({
    queryKey: queryKeys.tm.conflictCount(tmId),
    queryFn: () => listTMConflicts(tmId, 0, 1).then(p => p.total ?? 0),
  })
  return data ?? 0
}
