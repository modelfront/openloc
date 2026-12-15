import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import ConfirmDialog from '@/components/ConfirmDialog'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { previewTMXliffImport, type TMImportOnConflict, type TMImportOptions, type TMImportUnits } from '@/api/tms'
import { useLastNonNull } from '@/hooks/useLastNonNull'
import { count } from '@/lib/plural'
import { queryKeys } from '@/lib/query-keys'
import { isXliffFilename } from '@/lib/source-file-formats'
import { DEFAULT_ON_CONFLICT, TMConflictPolicyField } from './TMConflictPolicyField'

interface Props {
  /** The TM the file goes into. */
  tmId: number
  /** The TMX or XLIFF file waiting for the choices; null closes the dialog. */
  file: File | null
  onCancel: () => void
  onImport: (file: File, options: TMImportOptions) => void
}

const UNITS_HELP: Record<TMImportUnits, string> = {
  confirmed: 'Units the file marks translated, reviewed, final or approved. Automatic and AI assistant approvals are left out.',
  all: 'Every unit with a translation, drafts and unreviewed ones included.',
}

/**
 * The choices of a TMX or XLIFF import, asked before the file is uploaded:
 * what a conflict does, and for XLIFF which units go in.
 */
export function TMFileImportDialog({ tmId, file, onCancel, onImport }: Props) {
  const [units, setUnits] = useState<TMImportUnits>('confirmed')
  const [includeLocked, setIncludeLocked] = useState(false)
  const [onConflict, setOnConflict] = useState<TMImportOnConflict>(DEFAULT_ON_CONFLICT)
  // Each new file starts from the defaults: a choice never carries over. The
  // choices stay while the dialog closes, so its text does not jump.
  const [choicesFor, setChoicesFor] = useState(file)
  if (file && file !== choicesFor) {
    setChoicesFor(file)
    setUnits('confirmed')
    setIncludeLocked(false)
    setOnConflict(DEFAULT_ON_CONFLICT)
  }
  // The dialog names its file through the close animation.
  const shown = useLastNonNull(file)
  const xliff = !!shown && isXliffFilename(shown.name)
  // The file's locked units, counted by the server. A file the count fails
  // for still imports; the import itself reports what is wrong with it.
  const preview = useQuery({
    queryKey: queryKeys.tm.xliffPreview(tmId, file),
    queryFn: () => previewTMXliffImport(tmId, file!),
    enabled: !!file && isXliffFilename(file.name),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
  })
  const locked = preview.data?.locked ?? 0
  const lockedNote = `${locked.toLocaleString()} of the file's ${count(preview.data?.units ?? 0, 'unit')} ${
    locked === 1 ? 'is locked (translate="no"). It is left out unless you include it.' : 'are locked (translate="no"). They are left out unless you include them.'
  }`
  const confirm = () => {
    if (!file) return
    onImport(file, isXliffFilename(file.name)
      ? { units, includeLocked: includeLocked && locked > 0, onConflict }
      : { onConflict })
  }
  return (
    <ConfirmDialog
      open={!!file}
      onOpenChange={(open) => { if (!open) onCancel() }}
      title={xliff ? 'Import XLIFF' : 'Import TMX'}
      description={xliff
        ? `Which units of ${shown?.name ?? 'the file'} go into this TM? They keep the file's languages and tags.`
        : `${shown?.name ?? 'The file'} goes into this TM with its languages, tags and dates.`}
      details={
        <div className="space-y-4">
          {xliff && (
            <div className="space-y-2">
              <ChoiceToggle
                value={units}
                onChange={setUnits}
                aria-label="Units to import"
                data-testid="tm-xliff-units"
                options={[
                  { value: 'confirmed', label: 'Confirmed only' },
                  { value: 'all', label: 'All with a translation' },
                ]}
              />
              <p className="text-sm text-muted-foreground" data-testid="tm-xliff-units-help">{UNITS_HELP[units]}</p>
              {locked > 0 && (
                <CheckboxField
                  checked={includeLocked}
                  onChange={setIncludeLocked}
                  label="Include locked units"
                  description={lockedNote}
                  data-testid="tm-xliff-include-locked"
                />
              )}
            </div>
          )}
          <TMConflictPolicyField value={onConflict} onChange={setOnConflict} />
        </div>
      }
      actionLabel="Import"
      variant="default"
      size="wide"
      testId="tm-file-import-confirm"
      onConfirm={confirm}
    />
  )
}
