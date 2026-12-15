import { useState, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  importTermCSV, importTermTBX, importTermSheet, previewTermImport, exportTermCSV, exportTermTBX,
  type TermImportResult, type TermSheetMapping, type TermSheetPreview,
} from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { errorText } from '@/lib/error-text'
import { useLastNonNull } from '@/hooks/useLastNonNull'

export type TermExportFormat = 'csv' | 'tbx'

/** Starts one import request; it reports the upload's progress in percent. */
type StartImport = (onProgress: (pct: number) => void) => { promise: Promise<TermImportResult>; abort: () => void }

export function useTerminologyImportExport(terminologyId: number, terminologyName: string) {
  const queryClient = useQueryClient()
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [uploadProgress, setUploadProgress] = useState<number | null>(null)
  // Once the bytes are all sent (100%), the request stays open while the server
  // parses + inserts — which can take minutes for a large TBX. Flip to an
  // "importing" phase so the banner stops claiming it's still uploading.
  const [importing, setImporting] = useState(false)
  const uploadAbortRef = useRef<(() => void) | null>(null)
  // A picked .xlsx or .csv that needs its columns mapped before the import.
  const [mapping, setMapping] = useState<{ file: File; preview: TermSheetPreview } | null>(null)
  const [mappingImporting, setMappingImporting] = useState(false)
  // Rendered through the close animation, after mapping is cleared.
  const shownMapping = useLastNonNull(mapping)

  // runImport sends one import request, shows its progress and reports the
  // result. It resolves true when the file brought terms in, also when the
  // import then had to stop: those terms are in the base, and the list shows
  // them.
  const runImport = async (start: StartImport): Promise<boolean> => {
    try {
      setUploadProgress(0)
      setImporting(false)
      const { promise, abort } = start((pct) => {
        setUploadProgress(pct)
        if (pct >= 100) setImporting(true) // bytes sent — server is now processing
      })
      uploadAbortRef.current = abort
      const result = await promise
      // A 0-import result is a failure, not a success — every row was skipped
      // (e.g. duplicate/invalid rows). Don't dress it up as a green success.
      if (result.imported === 0) {
        toast.error(`No terms imported${result.skipped > 0 ? ` (${result.skipped} skipped)` : ''}`)
        return false
      }
      const counts = `Imported ${result.imported} terms${result.skipped > 0 ? ` (${result.skipped} skipped)` : ''}`
      if (result.warning) toast.warning(`${counts}. ${result.warning}`)
      else toast.success(counts)
      // Refresh the concept list + language chips + base list (counts) so the
      // newly imported concepts appear without a manual reload.
      queryClient.invalidateQueries({ queryKey: queryKeys.concepts.allByBase(terminologyId) })
      queryClient.invalidateQueries({ queryKey: queryKeys.termBaseLanguages(terminologyId) })
      queryClient.invalidateQueries({ queryKey: queryKeys.terminology.all })
      return true
    } catch (err) {
      const msg = errorText(err, 'Unknown error')
      if (msg !== 'Upload cancelled') toast.error(`Import failed: ${msg}`)
      return false
    } finally {
      uploadAbortRef.current = null
      setUploadProgress(null)
      setImporting(false)
    }
  }

  const handleImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    e.target.value = ''
    // Dispatch by file extension. .tbx / .xml → the TBX importer (TBX is XML
    // and is commonly exported with a .xml extension; the backend validates
    // the root element). .xlsx and .csv are read first: a CSV with the plain
    // header imports as it is, anything else opens the mapping step.
    // Every other extension goes to the plain CSV importer.
    const lower = file.name.toLowerCase()
    if (lower.endsWith('.tbx') || lower.endsWith('.xml')) {
      await runImport(onProgress => importTermTBX(terminologyId, file, onProgress))
      return
    }
    if (!lower.endsWith('.xlsx') && !lower.endsWith('.csv')) {
      await runImport(onProgress => importTermCSV(terminologyId, file, onProgress))
      return
    }
    const readingToast = `term-import-reading-${terminologyId}`
    toast.loading(`Reading ${file.name}…`, { id: readingToast })
    let preview: TermSheetPreview
    try {
      preview = await previewTermImport(terminologyId, file)
    } catch (err) {
      toast.error(`Import failed: ${errorText(err, 'Unknown error')}`)
      return
    } finally {
      toast.dismiss(readingToast)
    }
    if (preview.format === 'csv' && preview.recognized) {
      await runImport(onProgress => importTermCSV(terminologyId, file, onProgress))
      return
    }
    setMapping({ file, preview })
  }

  // The mapping step's Import. The dialog closes when terms came in. A
  // refused mapping or file wrote nothing, and keeps the user's choices.
  const importMapped = async (sheetMapping: TermSheetMapping) => {
    if (!mapping) return
    setMappingImporting(true)
    const imported = await runImport(onProgress => importTermSheet(terminologyId, mapping.file, sheetMapping, onProgress))
    setMappingImporting(false)
    if (imported) setMapping(null)
  }

  // Export the whole base: source → all languages present. CSV uses the base's
  // source_language + a target_language column for every other language; TBX is
  // the multilingual concept export. No per-language options.
  const handleExport = async (format: TermExportFormat = 'csv') => {
    try {
      if (format === 'tbx') {
        await exportTermTBX(terminologyId, terminologyName)
        toast.success('TBX file downloaded')
      } else {
        await exportTermCSV(terminologyId, terminologyName, { targets: [] })
        toast.success('CSV downloaded (all languages)')
      }
    } catch (err) {
      toast.error(`Export failed: ${errorText(err, 'Unknown error')}`)
    }
  }

  const cancelUpload = () => {
    uploadAbortRef.current?.()
    toast.info('Upload cancelled')
  }

  const mappingDialog = {
    open: mapping !== null,
    fileName: shownMapping?.file.name ?? '',
    preview: shownMapping?.preview ?? null,
    importing: mappingImporting,
    onImport: importMapped,
    onCancel: () => setMapping(null),
  }

  return { fileInputRef, uploadProgress, importing, handleImport, handleExport, cancelUpload, mappingDialog }
}
