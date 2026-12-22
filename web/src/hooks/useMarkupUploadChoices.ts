import { useEffect, useState } from 'react'
import { useQueryClient, type QueryClient } from '@tanstack/react-query'

import { inspectMarkup, type MarkupInspection } from '@/api'
import { useOnChange } from '@/hooks/useOnChange'
import { mapWithConcurrency } from '@/lib/concurrency'
import { isMarkupFilename } from '@/lib/filter-formats'
import { queryKeys } from '@/lib/query-keys'
import { inspectRefused } from '@/lib/xlsx-columns'

/** Stable per file of an upload batch, for keys and test ids. */
export function uploadKey(file: File, i: number): string {
  return `${i}-${file.name}-${file.size}-${file.lastModified}`
}

/** Files inspected at once: a whole Flare project can be thousands of topics. */
const INSPECT_READS = 8
/** How often a failed inspection is tried again, and the pause between. */
const INSPECT_RETRIES = 2
const INSPECT_RETRY_DELAY_MS = 500

/** The inspection of each .htm, .html and Flare file of a batch, by upload key. */
export type MarkupInspections = Record<string, MarkupInspection>

/** What the server said about a batch's .htm, .html and Flare files: the
 *  inspection of each, and the error of each read that failed. */
export interface MarkupRead {
  inspections: MarkupInspections
  failed: Record<string, unknown>
}

// The server reads a topic by the MadCap namespace on its root and tracked
// changes by their MadCap: names, so a file whose text never says MadCap is
// a web page, or a Flare file without changes, and needs no inspection.
async function mentionsMadCap(file: File): Promise<boolean> {
  return (await file.text()).includes('MadCap')
}

/**
 * Asks the server what each .htm, .html and Flare file of `files` is: its
 * format and whether it has tracked changes. A file the server refuses to
 * read is left out: its upload reports the problem. Any other failed read is
 * tried again, then lands in `failed`. Cached per file, so the New project
 * check and its dialog read a file once.
 */
export async function inspectMarkupFiles(queryClient: QueryClient, projectId: number, files: File[]): Promise<MarkupRead> {
  const read: MarkupRead = { inspections: {}, failed: {} }
  const markup = files.flatMap((file, i) => (isMarkupFilename(file.name) ? [{ file, key: uploadKey(file, i) }] : []))
  await mapWithConcurrency(markup, INSPECT_READS, async ({ file, key }) => {
    try {
      if (!(await mentionsMadCap(file))) return
      read.inspections[key] = await queryClient.fetchQuery({
        queryKey: queryKeys.markupInspect.byFile(projectId, key),
        queryFn: () => inspectMarkup(projectId, file),
        staleTime: Infinity,
        retry: (failures, err) => failures < INSPECT_RETRIES && !inspectRefused(err),
        retryDelay: INSPECT_RETRY_DELAY_MS,
      })
    } catch (err) {
      if (!inspectRefused(err)) read.failed[key] = err
    }
  })
  return read
}

/** What to do with a file's tracked changes. */
export type TrackedChangesAnswer = 'accept' | 'skip'

export interface TrackedChangesEntry {
  file: File
  key: string
  /** Null until the uploader chooses. */
  answer: TrackedChangesAnswer | null
  setAnswer: (answer: TrackedChangesAnswer) => void
}

/** A file the server could not read: the upload waits for a retry. */
export interface MarkupReadFailure {
  file: File
  key: string
  error: unknown
}

/**
 * The .htm, .html and Flare part of an upload dialog: inspects those files,
 * and asks, for each that has tracked changes, whether to read them as
 * accepted or not upload the file. `inspections` tell the filter profile
 * picks a topic from a web page. `answers` is what the upload queue takes as
 * `trackedChanges`.
 */
export function useMarkupUploadChoices(projectId: number, files: File[], enabled: boolean) {
  const queryClient = useQueryClient()
  const [read, setRead] = useState<{ files: File[]; attempt: number; result: MarkupRead } | null>(null)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!enabled) return
    let live = true
    void inspectMarkupFiles(queryClient, projectId, files).then(result => {
      if (live) setRead({ files, attempt, result })
    })
    return () => { live = false }
  }, [queryClient, projectId, files, enabled, attempt])
  const done = read?.files === files && read.attempt === attempt
  const result: MarkupRead = done ? read.result : { inspections: {}, failed: {} }
  const pending = enabled && !done && files.some(f => isMarkupFilename(f.name))

  const keys = files.map(uploadKey)
  const [chosen, setChosen] = useState<Record<string, TrackedChangesAnswer>>({})
  // Each opening asks again. Keyed on the files' names, not the array: a
  // closed dialog passes a fresh empty one on every render.
  useOnChange([keys.join('|'), enabled], () => setChosen({}))

  const entries: TrackedChangesEntry[] = files.flatMap((file, i) => {
    const key = keys[i]
    if (!result.inspections[key]?.tracked_changes) return []
    return [{ file, key, answer: chosen[key] ?? null, setAnswer: answer => setChosen(prev => ({ ...prev, [key]: answer })) }]
  })
  const setAll = (answer: TrackedChangesAnswer) => setChosen(Object.fromEntries(entries.map(e => [e.key, answer])))
  const failures: MarkupReadFailure[] = files.flatMap((file, i) => (keys[i] in result.failed ? [{ file, key: keys[i], error: result.failed[keys[i]] }] : []))
  const retry = () => setAttempt(a => a + 1)

  const unanswered = entries.find(e => e.answer === null)
  /** Why the upload is held, or null when it may go. */
  const hold = pending
    ? 'Checking the files…'
    : failures.length > 0
      ? `Could not read ${failures[0].file.name}. Retry it, or cancel.`
      : unanswered ? `Choose what to do with the tracked changes in ${unanswered.file.name}.` : null
  const answers = () => new Map<File, TrackedChangesAnswer>(entries.flatMap(e => (e.answer ? [[e.file, e.answer] as const] : [])))

  return { inspections: result.inspections, entries, setAll, failures, retry, hold, answers }
}

export type MarkupUploadChoices = ReturnType<typeof useMarkupUploadChoices>
