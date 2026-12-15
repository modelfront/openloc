import { useRef, useState } from 'react'
import { toast } from 'sonner'
import { previewTMSheetImport, type TMImportOnConflict, type TMSheetMapping, type TMSheetPreview } from '@/api/tms'
import { SheetMappingDialog } from '@/components/sheet-import/SheetMappingDialog'
import { useLastNonNull } from '@/hooks/useLastNonNull'
import { useTMConflictCount } from '@/hooks/useTMConflictCount'
import type { useTMImport } from '@/hooks/useTMImport'
import { errorText } from '@/lib/error-text'
import { XLIFF_EXTENSIONS } from '@/lib/source-file-formats'
import { DEFAULT_ON_CONFLICT, TMConflictPolicyField } from './TMConflictPolicyField'
import { TMConflictReviewDialog } from './TMConflictReviewDialog'
import { TMFileImportDialog } from './TMFileImportDialog'
import { TMImportHistoryDialog } from './TMImportHistoryDialog'
import { TMImportMenu } from './TMImportMenu'
import { TM_SHEET_FIELDS } from './tm-sheet-fields'

const SHEET_EXTENSIONS = ['.xlsx', '.csv']
const TM_IMPORT_ACCEPT = ['.tmx', ...XLIFF_EXTENSIONS, ...SHEET_EXTENSIONS].join(',')

const isSheetFilename = (name: string) => SHEET_EXTENSIONS.some(ext => name.toLowerCase().endsWith(ext))

interface Props {
  tmId: number
  /** The TM's source language: the language a column takes when the user
   *  makes it the source. */
  sourceLanguage: string
  tmImport: ReturnType<typeof useTMImport>
}

/**
 * The TM page's import: the Import menu, the file picker and the step a file
 * needs before it goes in. Every file asks what a conflict does; an XLIFF
 * also asks which units to take, an Excel or CSV file which columns hold the
 * source and the targets. Also the review of the conflicts imports held.
 */
export function TMImportControls({ tmId, sourceLanguage, tmImport }: Props) {
  const fileInputRef = useRef<HTMLInputElement>(null)
  // A picked TMX or XLIFF waiting for its choices.
  const [pendingFile, setPendingFile] = useState<File | null>(null)
  const [historyOpen, setHistoryOpen] = useState(false)
  // A picked .xlsx or .csv waiting for its column mapping.
  const [sheet, setSheet] = useState<{ file: File; preview: TMSheetPreview } | null>(null)
  const [sheetOnConflict, setSheetOnConflict] = useState<TMImportOnConflict>(DEFAULT_ON_CONFLICT)
  const [sheetUploading, setSheetUploading] = useState(false)
  // Rendered through the close animation, after sheet is cleared.
  const shownSheet = useLastNonNull(sheet)
  const conflicts = useTMConflictCount(tmId)

  const readSheet = async (file: File) => {
    const reading = `tm-import-reading-${tmId}`
    toast.loading(`Reading ${file.name}…`, { id: reading })
    try {
      const preview = await previewTMSheetImport(tmId, file)
      setSheetOnConflict(DEFAULT_ON_CONFLICT)
      setSheet({ file, preview })
    } catch (err) {
      toast.error(`Import failed: ${errorText(err, 'Unknown error')}`)
    } finally {
      toast.dismiss(reading)
    }
  }

  const handlePick = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    // So the same file can be picked again.
    e.target.value = ''
    if (isSheetFilename(file.name)) void readSheet(file)
    else setPendingFile(file)
  }

  // The mapping step's Import. The dialog closes once the server took the
  // file; a refused mapping keeps the user's choices.
  const importSheet = async (mapping: TMSheetMapping) => {
    if (!sheet) return
    setSheetUploading(true)
    const started = await tmImport.start(sheet.file, { mapping, onConflict: sheetOnConflict })
    setSheetUploading(false)
    if (started) setSheet(null)
  }

  const closeHistory = () => { setHistoryOpen(false); tmImport.clearFinished() }

  return (
    <>
      <input
        ref={fileInputRef}
        type="file"
        accept={TM_IMPORT_ACCEPT}
        onChange={handlePick}
        className="hidden"
        data-testid="tm-import-input"
      />
      <TMFileImportDialog
        tmId={tmId}
        file={pendingFile}
        onCancel={() => setPendingFile(null)}
        onImport={(file, options) => { setPendingFile(null); void tmImport.start(file, options) }}
      />
      <SheetMappingDialog
        open={sheet !== null}
        fileName={shownSheet?.file.name ?? ''}
        preview={shownSheet?.preview ?? null}
        sourceLanguage={sourceLanguage}
        importing={sheetUploading}
        onImport={importSheet}
        onCancel={() => setSheet(null)}
        extra={<TMConflictPolicyField value={sheetOnConflict} onChange={setSheetOnConflict} />}
        fields={TM_SHEET_FIELDS}
        testId="tm-sheet-import"
      />
      <TMImportHistoryDialog
        tmId={tmId}
        open={historyOpen || tmImport.finishedId !== null}
        openImportId={tmImport.finishedId}
        onClose={closeHistory}
        onReviewConflicts={() => { closeHistory(); tmImport.openReview() }}
      />
      <TMConflictReviewDialog tmId={tmId} open={tmImport.reviewOpen} onClose={tmImport.closeReview} />
      <TMImportMenu
        tmId={tmId}
        importing={!!tmImport.activeImport}
        onImportFile={() => fileInputRef.current?.click()}
        onShowHistory={() => setHistoryOpen(true)}
        conflicts={conflicts}
        onReviewConflicts={tmImport.openReview}
      />
    </>
  )
}
