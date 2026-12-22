import { useState } from 'react'

import { inspectXMLLimit, type XMLLimit, type XMLLimitInspection } from '@/api'
import type { XMLLimitAnswer } from '@/hooks/useUploadQueue'
import { useFilterProfiles } from '@/hooks/useFilterProfiles'
import { useOnChange } from '@/hooks/useOnChange'
import { useUploadInspections } from '@/hooks/useUploadInspections'
import { queryKeys } from '@/lib/query-keys'
import { asksXMLLimit, isXMLFile } from '@/lib/xml-limit'

export interface XMLLimitUploadEntry {
  file: File
  /** Stable per file of the batch, for keys and test ids. */
  key: string
  pending: boolean
  inspection: XMLLimitInspection | undefined
  /** Null when the file asks nothing: no likely limit, its filter profile names one, or it could not be read. */
  choice: XMLLimit | null
  setChoice: (limit: XMLLimit) => void
}

/**
 * The XML part of an upload dialog: reads each .xml of the batch and, for a
 * file with a likely character limit, holds where the limit is, starting from
 * the suggestion. `answers` is what the upload queue takes as `limits`. The
 * question is optional: a file that cannot be read asks nothing and holds
 * nothing, and its upload reports a file that is broken.
 */
export function useXMLLimitUploadChoices(
  projectId: number,
  files: File[],
  enabled: boolean,
  filterProfileOf: (file: File) => number | undefined = () => undefined,
) {
  const { endings } = useFilterProfiles()
  const { inspections, batch } = useUploadInspections(
    projectId, files.filter(f => isXMLFile(f, endings)), enabled, filterProfileOf, queryKeys.xmlLimitInspect.byFile, inspectXMLLimit,
  )
  const [edits, setEdits] = useState<Record<string, XMLLimit>>({})
  useOnChange([batch, enabled], () => setEdits({}))

  const entries: XMLLimitUploadEntry[] = inspections.map(({ data: inspection, readKey, file, key, pending }) => ({
    file,
    key,
    pending,
    inspection,
    // An edit belongs to one reading: a new profile starts from its suggestion.
    choice: inspection && asksXMLLimit(inspection) ? edits[readKey] ?? inspection.suggested! : null,
    setChoice: limit => setEdits(prev => ({ ...prev, [readKey]: limit })),
  }))

  /** Why the upload is held, or null when it may go. */
  const hold = entries.some(e => e.pending) ? 'Reading the XML files…' : null
  const answers = () => new Map<File, XMLLimitAnswer>(entries.map(e => [e.file, e.choice]))

  return { entries, hold, answers }
}
