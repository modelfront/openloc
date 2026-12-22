import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { inspectRefused, isXLSXFile } from '../lib/xlsx-columns'
import { asksXMLLimit, isXMLFile } from '../lib/xml-limit'
import {
  inspectXLSX, inspectXMLLimit, uploadFile,
  type UploadResult, type XLSXInspection, type XLSXLayout, type XMLLimit, type XMLLimitInspection,
} from '../api'
import type { TrackedChangesAnswer } from './useMarkupUploadChoices'
import { useFilterProfiles } from './useFilterProfiles'

/** How often a failed read of a file is tried again, and the pause between. */
const INSPECT_RETRIES = 2
const INSPECT_RETRY_DELAY_MS = 500

export interface UploadProgress {
  /** Files finished so far in this batch. */
  current: number
  total: number
  /** Byte percentage (0–100) of the file uploading right now. */
  pct: number
  fileName: string
}

/** An .xlsx without language codes in row 1, waiting for its columns. */
export interface LayoutQuestion {
  file: File
  inspection: XLSXInspection
  suggested: XLSXLayout
}

/** A layout; null to translate every text cell; 'skip' to not upload the file. */
export type LayoutAnswer = XLSXLayout | null | 'skip'

/** An .xml with a likely character limit, waiting for where the limit is. */
export interface XMLLimitQuestion {
  file: File
  inspection: XMLLimitInspection
}

/** Where the limit is (an empty kind for none); null when the file asks nothing; 'skip' to not upload the file. */
export type XMLLimitAnswer = XMLLimit | null | 'skip'

export interface UploadBatchOptions {
  /** Whether the batch asks for an automatic analysis. */
  analyze?: boolean
  /** Answers already given for some of the files: those are not asked. */
  layouts?: ReadonlyMap<File, LayoutAnswer>
  /** The same for the character limit of .xml files. */
  limits?: ReadonlyMap<File, XMLLimitAnswer>
  /** The filter profile picked for some of the files, instead of the
   *  project's for their format: their .xlsx is read, and they upload, with it. */
  filterProfiles?: ReadonlyMap<File, number>
  /** What to do with each MadCap Flare file's tracked changes: read them as
   *  accepted, or not upload the file. */
  trackedChanges?: ReadonlyMap<File, TrackedChangesAnswer>
}

/**
 * Reads a workbook before its upload. A file the server refuses is null: its
 * upload reports the problem in its own toast. Any other failed read is tried
 * again, then the file is skipped: it never uploads without the uploader's
 * answer.
 */
async function readWorkbook(file: File, read: () => Promise<XLSXInspection>): Promise<XLSXInspection | null | 'skip'> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await read()
    } catch (err) {
      if (inspectRefused(err)) return null
      if (attempt >= INSPECT_RETRIES) {
        toast.error(`Could not read ${file.name}. Add it again to upload it.`)
        return 'skip'
      }
      await new Promise(resolve => setTimeout(resolve, INSPECT_RETRY_DELAY_MS))
    }
  }
}

/** One question at a time, shown by the caller's dialog until it is answered. */
function useQuestion<Q, A>() {
  const [question, setQuestion] = useState<Q | null>(null)
  const resolveRef = useRef<((answer: A) => void) | null>(null)
  const ask = useCallback((q: Q) => new Promise<A>(resolve => {
    resolveRef.current = resolve
    setQuestion(q)
  }), [])
  const answer = useCallback((a: A) => {
    const resolve = resolveRef.current
    resolveRef.current = null
    setQuestion(null)
    resolve?.(a)
  }, [])
  return { question, ask, answer }
}

/**
 * Uploads a batch of files to a project one at a time, reporting progress.
 * Success and failure toasts are the hook's; `onUploaded` is where the caller
 * refreshes whatever the new file made stale.
 *
 * An .xlsx without language codes in row 1 and without an answer in
 * `layouts` waits in `layoutQuestion` until the caller's Excel columns dialog
 * calls `answerLayout`. An .xml with a likely character limit and without an
 * answer in `limits` waits in `limitQuestion` the same way; one that cannot
 * be read asks nothing.
 */
export function useUploadQueue(onUploaded?: (projectId: number, file: File, result: UploadResult) => void) {
  const [progress, setProgress] = useState<UploadProgress | null>(null)
  const queueRef = useRef<File[]>([])
  const optionsRef = useRef<UploadBatchOptions>({})
  const projectIdRef = useRef<number>(0)
  const { question: layoutQuestion, ask: askLayoutQuestion, answer: answerLayout } = useQuestion<LayoutQuestion, LayoutAnswer>()
  const { question: limitQuestion, ask: askLimitQuestion, answer: answerLimit } = useQuestion<XMLLimitQuestion, XMLLimitAnswer>()
  const answeredRef = useRef(new Map<File, LayoutAnswer>())
  const limitsRef = useRef(new Map<File, XMLLimitAnswer>())
  const filterRef = useRef(new Map<File, number>())
  const changesRef = useRef(new Map<File, TrackedChangesAnswer>())
  const onUploadedRef = useRef(onUploaded)
  useEffect(() => {
    onUploadedRef.current = onUploaded
  }, [onUploaded])
  // The org's extra file endings: a .pxml read as XML may ask the XML question.
  // Read from the cache the upload's own screen fills; the queue fetches nothing.
  const { endings } = useFilterProfiles({ enabled: false })
  const endingsRef = useRef(endings)
  useEffect(() => {
    endingsRef.current = endings
  }, [endings])

  const askLayout = useCallback(async (projectId: number, file: File, filterProfileId: number | undefined): Promise<LayoutAnswer> => {
    if (!isXLSXFile(file, endingsRef.current)) return null
    const given = answeredRef.current.get(file)
    if (given !== undefined) {
      answeredRef.current.delete(file)
      return given
    }
    const inspection = await readWorkbook(file, () => inspectXLSX(projectId, file, filterProfileId))
    if (inspection === null || inspection === 'skip') return inspection
    const suggested = inspection.suggested_layout
    if (inspection.bilingual || !suggested) return null
    return askLayoutQuestion({ file, inspection, suggested })
  }, [askLayoutQuestion])

  const askLimit = useCallback(async (projectId: number, file: File, filterProfileId: number | undefined): Promise<XMLLimitAnswer> => {
    if (!isXMLFile(file, endingsRef.current)) return null
    const given = limitsRef.current.get(file)
    if (given !== undefined) {
      limitsRef.current.delete(file)
      return given
    }
    // The question is optional: a file that cannot be read uploads without
    // it, and its upload reports a file that is broken.
    const inspection = await inspectXMLLimit(projectId, file, filterProfileId).catch(() => null)
    return inspection && asksXMLLimit(inspection) ? askLimitQuestion({ file, inspection }) : null
  }, [askLimitQuestion])

  // One loop per batch: it ends when the queue runs dry. `start` only kicks
  // it off when no loop is running, so files never upload in parallel.
  const drain = useCallback(async () => {
    for (;;) {
      const file = queueRef.current.shift()
      if (!file) {
        setProgress(null)
        return
      }
      const projectId = projectIdRef.current
      setProgress(prev => prev ? { ...prev, current: prev.current + 1, pct: 0, fileName: file.name } : null)
      try {
        const filterProfileId = filterRef.current.get(file)
        filterRef.current.delete(file)
        const changes = changesRef.current.get(file)
        changesRef.current.delete(file)
        if (changes === 'skip') continue
        const answer = await askLayout(projectId, file, filterProfileId)
        if (answer === 'skip') continue
        const limit = await askLimit(projectId, file, filterProfileId)
        if (limit === 'skip') continue
        const result = await uploadFile(projectId, file, pct => {
          setProgress(prev => prev ? { ...prev, pct } : null)
        }, {
          analyze: optionsRef.current.analyze, xlsxLayout: answer ?? undefined, xmlLimit: limit ?? undefined, filterProfileId,
          acceptTrackedChanges: changes === 'accept' || undefined,
        })
        onUploadedRef.current?.(projectId, file, result)
        toast.success(`Uploaded ${file.name}`)
        for (const w of result.warnings ?? []) {
          toast.warning(w, { duration: 8000 })
        }
      } catch (err) {
        toast.error(`Failed to upload ${file.name}: ${(err as Error).message}`)
      }
    }
  }, [askLayout, askLimit])

  /** Queue a batch. A batch already running is extended, not replaced. */
  const start = useCallback((projectId: number, files: File[], options: UploadBatchOptions = {}) => {
    if (files.length === 0) return
    const running = queueRef.current.length > 0 || progress !== null
    projectIdRef.current = projectId
    optionsRef.current = options
    options.layouts?.forEach((answer, file) => answeredRef.current.set(file, answer))
    options.limits?.forEach((answer, file) => limitsRef.current.set(file, answer))
    options.filterProfiles?.forEach((id, file) => filterRef.current.set(file, id))
    options.trackedChanges?.forEach((answer, file) => changesRef.current.set(file, answer))
    queueRef.current.push(...files)
    if (running) {
      setProgress(prev => prev ? { ...prev, total: prev.total + files.length } : null)
      return
    }
    setProgress({ current: 0, total: files.length, pct: 0, fileName: '' })
    void drain()
  }, [drain, progress])

  return { progress, uploading: progress !== null, start, layoutQuestion, answerLayout, limitQuestion, answerLimit }
}
