import { useQueries, useQueryClient, type QueryKey } from '@tanstack/react-query'

import { uploadKey } from '@/hooks/useMarkupUploadChoices'
import { inspectRefused } from '@/lib/xlsx-columns'

export interface UploadInspection<T> {
  file: File
  /** Stable per file of the batch, for keys and test ids. */
  key: string
  /** The key of one reading: the file with the filter profile it is read with. */
  readKey: string
  /** Still being read, or waiting for the file before it. */
  pending: boolean
  /** The read failed for a reason other than the file: worth another try. */
  failed: boolean
  error: unknown
  retry: () => void
  data: T | undefined
}

/**
 * Reads each file of an upload batch before it is stored, one at a time, so a
 * batch of large files does not land on the server together. A file is read
 * again for each filter profile it is picked with. `batch` names the files
 * read: a new value is a new batch.
 */
export function useUploadInspections<T>(
  projectId: number,
  files: File[],
  enabled: boolean,
  filterProfileOf: (file: File) => number | undefined,
  queryKey: (projectId: number, file: string) => QueryKey,
  read: (projectId: number, file: File, filterProfileId?: number) => Promise<T>,
): { inspections: UploadInspection<T>[]; batch: string } {
  const queryClient = useQueryClient()
  const keys = files.map(uploadKey)
  const profiles = files.map(filterProfileOf)
  const readKeys = keys.map((k, i) => (profiles[i] === undefined ? k : `${k}@${profiles[i]}`))
  const settled = (key: string) => {
    const status = queryClient.getQueryState(queryKey(projectId, key))?.status
    return status === 'success' || status === 'error'
  }
  const queries = useQueries({
    queries: files.map((file, i) => ({
      queryKey: queryKey(projectId, readKeys[i]),
      queryFn: () => read(projectId, file, profiles[i]),
      enabled: enabled && readKeys.slice(0, i).every(settled),
      staleTime: Infinity,
      retry: false,
    })),
  })
  const inspections = files.map((file, i): UploadInspection<T> => {
    const query = queries[i]
    return {
      file,
      key: keys[i],
      readKey: readKeys[i],
      pending: enabled && query.status === 'pending',
      failed: query.status === 'error' && !inspectRefused(query.error),
      error: query.error,
      retry: () => { void query.refetch() },
      data: query.data,
    }
  })
  return { inspections, batch: keys.join('|') }
}
