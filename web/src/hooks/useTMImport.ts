import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { importTMFile, listTMImports, type TMImport, type TMImportOptions } from '@/api/tms'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'
import { invalidateTMContext } from '@/lib/query-invalidation'

/** How often a running import's progress is read. */
const POLL_MS = 1000

/** How many reads in a row may fail before the import is no longer followed. */
const MAX_FAILED_POLLS = 30

/**
 * One TM's import flow: the upload with its progress, then the import the
 * server runs in the background, followed until it ends. `finishedId` names
 * the import that just completed, for the result dialog. A read that fails is
 * tried again; the following stops when the page is left.
 */
export function useTMImport(tmId: number) {
  const queryClient = useQueryClient()
  const [activeImport, setActiveImport] = useState<TMImport | null>(null)
  const [reviewOpen, setReviewOpen] = useState(false)
  /** 0–100 while the file uploads, null otherwise. */
  const [uploadProgress, setUploadProgress] = useState<number | null>(null)
  const [finishedId, setFinishedId] = useState<number | null>(null)
  const uploadAbortRef = useRef<(() => void) | null>(null)
  const mountedRef = useRef(true)
  const pollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      if (pollTimerRef.current) clearTimeout(pollTimerRef.current)
    }
  }, [])

  const follow = useCallback((importId: number) => {
    let failed = 0
    const poll = async () => {
      if (!mountedRef.current) return
      let imports: TMImport[]
      try {
        imports = await listTMImports(tmId)
        failed = 0
      } catch {
        if (!mountedRef.current) return
        failed++
        if (failed >= MAX_FAILED_POLLS) {
          setActiveImport(null)
          toast.error("Couldn't follow the import. Open Import history to see how it ended.")
          return
        }
        pollTimerRef.current = setTimeout(poll, POLL_MS)
        return
      }
      if (!mountedRef.current) return
      // The Import menu and the import history read this list: each read
      // keeps them on the import as it runs and as it ends.
      queryClient.setQueryData(queryKeys.tm.imports(tmId), imports)
      const imp = imports.find(i => i.id === importId)
      if (!imp) {
        setActiveImport(null)
        return
      }
      setActiveImport(imp)
      if (imp.status === 'completed') {
        setActiveImport(null)
        invalidateTMContext(queryClient, tmId)
        setFinishedId(imp.id)
        return
      }
      if (imp.status === 'failed') {
        toast.error(`Import failed: ${imp.error_message || 'Unknown error'}`)
        setActiveImport(null)
        invalidateTMContext(queryClient, tmId)
        return
      }
      pollTimerRef.current = setTimeout(poll, POLL_MS)
    }
    void poll()
  }, [tmId, queryClient])

  /** Uploads the file and follows its import. Resolves true when the server
   *  took the file; a refused file or upload shows why and resolves false. */
  const start = useCallback(async (file: File, options?: TMImportOptions): Promise<boolean> => {
    try {
      setUploadProgress(0)
      const { promise, abort } = importTMFile(tmId, file, setUploadProgress, options)
      uploadAbortRef.current = abort
      const imp = await promise
      uploadAbortRef.current = null
      setUploadProgress(null)
      setActiveImport(imp)
      toast.info('Import started...')
      follow(imp.id)
      return true
    } catch (err) {
      uploadAbortRef.current = null
      setUploadProgress(null)
      const msg = errorText(err, 'Unknown error')
      if (msg !== 'Upload cancelled') toast.error(`Import failed: ${msg}`)
      return false
    }
  }, [tmId, follow])

  const cancelUpload = useCallback(() => {
    uploadAbortRef.current?.()
    toast.info('Upload cancelled')
  }, [])

  return {
    activeImport,
    uploadProgress,
    /** The import that just completed; null once `clearFinished` ran. */
    finishedId,
    clearFinished: useCallback(() => setFinishedId(null), []),
    /** The conflicts the TM's imports held are open for review. */
    reviewOpen,
    openReview: useCallback(() => setReviewOpen(true), []),
    closeReview: useCallback(() => setReviewOpen(false), []),
    start,
    cancelUpload,
  }
}
