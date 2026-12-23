import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useOnChange } from '@/hooks/useOnChange'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { CheckboxList } from '@/components/ui/checkbox-list'
import { Alert } from '@/components/ui/alert'
import { LanguageCode } from '@/components/ui/language-code'
import { TextLink } from '@/components/ui/text-link'
import { invalidateTMContext } from '@/lib/query-invalidation'
import { tmProfilePath } from '@/lib/asset-links'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { getProjectSettings, type SaveFileToTMOptions, type SaveToTMSummary } from '../api'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: number
  /** What is saved: the file and its language, or the file. */
  subject: ReactNode
  /** The file's target languages. With two or more, the dialog lets the user
   *  pick which ones to save (all ticked) and sends them as target_languages. */
  languages?: string[]
  save: (opts: SaveFileToTMOptions) => Promise<SaveToTMSummary>
}

// Why a segment was left out, in the order the summary lists them. The
// no-write-TM reason is rendered on its own, with the languages and a link.
const SKIP_LABELS: { key: Exclude<keyof SaveToTMSummary['skipped'], 'no_write_tm'>; label: string }[] = [
  { key: 'unconfirmed', label: 'not confirmed' },
  { key: 'auto_approved', label: 'approved by an AI step or the assistant' },
  { key: 'empty', label: 'empty' },
]

/**
 * Save to TM for a job or a file: pick the options, run it, then read what was
 * saved and what was skipped. The workflow is not touched.
 */
export default function SaveToTMDialog({ open, onOpenChange, projectId, subject, languages = [], save }: Props) {
  const queryClient = useQueryClient()
  const [includeUnconfirmed, setIncludeUnconfirmed] = useState(false)
  const pickLanguages = languages.length > 1
  const [pickedLanguages, setPickedLanguages] = useState<Set<string>>(() => new Set(languages))
  const [summary, setSummary] = useState<SaveToTMSummary | null>(null)
  // The languages the run covered, named in the result; unset when there was nothing to pick.
  const [savedLanguages, setSavedLanguages] = useState<string[] | undefined>()
  const settingsPath = `/projects/${projectId}/settings`

  const { data: settings } = useQuery({
    queryKey: queryKeys.project.settings(projectId),
    queryFn: () => getProjectSettings(projectId),
    enabled: open,
  })
  const includesAI = settings?.project.tm_save_auto_approved

  useOnChange([open], () => {
    if (open) {
      setIncludeUnconfirmed(false)
      setPickedLanguages(new Set(languages))
      setSavedLanguages(undefined)
      setSummary(null)
    }
  })

  const saveMut = useMutationWithToast({
    mutationFn: save,
    // The dialog shows the result itself.
    successMessage: () => null,
    errorMessage: 'Save to TM failed',
    onSuccess: (data) => {
      setSummary(data)
      if (data.tm_writes > 0) invalidateTMContext(queryClient)
    },
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={saveMut.isPending}>
      <DialogContent onClick={e => e.stopPropagation()} data-testid="save-to-tm-dialog">
        <DialogHeader>
          <DialogTitle>Save to translation memory</DialogTitle>
          <DialogDescription>{subject}</DialogDescription>
        </DialogHeader>
        {summary ? <SaveToTMResult summary={summary} languages={savedLanguages} settingsPath={settingsPath} /> : (
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
              Saves approved segments to every translation memory with Write in the project settings. The workflow
              step stays where it is.
            </p>
            {includesAI !== undefined && (
              <p className="text-sm text-muted-foreground" data-testid="save-to-tm-ai-setting">
                {includesAI
                  ? 'Segments approved by an AI step or the assistant are included. '
                  : 'Segments approved by an AI step or the assistant are left out. '}
                {settings?.tm_profile
                  ? <TextLink to={tmProfilePath(settings.tm_profile.id)}>Change in TM profile</TextLink>
                  : <TextLink to={settingsPath}>Choose a TM profile</TextLink>}
              </p>
            )}
            {pickLanguages && (
              <CheckboxList
                label="Target languages"
                items={languages.map(lang => ({ key: lang, label: <LanguageCode code={lang} /> }))}
                selected={pickedLanguages}
                onChange={setPickedLanguages}
                data-testid="save-to-tm-languages"
              />
            )}
            <CheckboxField
              checked={includeUnconfirmed}
              onChange={setIncludeUnconfirmed}
              label="Also save unconfirmed segments"
              description="Translated segments nobody confirmed yet."
              data-testid="save-to-tm-include-unconfirmed"
            />
            {includeUnconfirmed && (
              <Alert tone="warning">
                Unconfirmed translations may be wrong. Every project that uses these translation memories will get them
                as matches.
              </Alert>
            )}
          </div>
        )}
        <DialogFooter>
          {summary ? (
            <Button onClick={() => onOpenChange(false)} data-testid="save-to-tm-close">Close</Button>
          ) : (
            <>
              <Button variant="outline" onClick={() => onOpenChange(false)} disabled={saveMut.isPending}>
                Cancel
              </Button>
              <Button
                onClick={() => {
                  const targetLanguages = pickLanguages ? languages.filter(l => pickedLanguages.has(l)) : undefined
                  setSavedLanguages(targetLanguages)
                  saveMut.mutate({
                    include_unconfirmed: includeUnconfirmed,
                    ...(targetLanguages && { target_languages: targetLanguages }),
                  })
                }}
                disabled={pickLanguages && pickedLanguages.size === 0}
                disabledReason="Tick at least one language to save."
                loading={saveMut.isPending}
                data-testid="save-to-tm-confirm"
              >
                Save to TM
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function savedSentence({ written, unchanged }: SaveToTMSummary): string {
  if (written > 0 && unchanged > 0) {
    return `Saved ${count(written, 'segment')} to translation memory. ${count(unchanged, 'other segment')} ${unchanged === 1 ? 'was' : 'were'} already up to date.`
  }
  if (written > 0) return `Saved ${count(written, 'segment')} to translation memory.`
  if (unchanged > 0) return `Translation memory was already up to date for ${count(unchanged, 'segment')}.`
  return 'Nothing was saved to translation memory.'
}

function SaveToTMResult({ summary, languages, settingsPath }: {
  summary: SaveToTMSummary
  languages?: string[]
  settingsPath: string
}) {
  const skipped = SKIP_LABELS.filter(s => summary.skipped[s.key] > 0)
  const noWriteTM = summary.skipped.no_write_tm
  return (
    <div className="space-y-2 text-sm" data-testid="save-to-tm-result">
      <p>{savedSentence(summary)}</p>
      {languages && (
        <p className="text-muted-foreground" data-testid="save-to-tm-result-languages">
          Target languages: <LanguageList codes={languages} />.
        </p>
      )}
      {(skipped.length > 0 || noWriteTM > 0) && (
        <>
          <p className="text-muted-foreground">Skipped:</p>
          <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
            {skipped.map(s => (
              <li key={s.key} data-testid={`save-to-tm-skipped-${s.key}`}>
                {count(summary.skipped[s.key], 'segment')}: {s.label}
              </li>
            ))}
            {noWriteTM > 0 && (
              <li data-testid="save-to-tm-skipped-no_write_tm">
                {count(noWriteTM, 'segment')}: no translation memory with Write for{' '}
                <LanguageList codes={summary.no_write_tm_languages} />
                . <TextLink to={settingsPath}>Add one in project settings</TextLink>
              </li>
            )}
          </ul>
        </>
      )}
    </div>
  )
}

function LanguageList({ codes }: { codes: string[] }) {
  return codes.map((lang, i) => <span key={lang}>{i > 0 && ', '}<LanguageCode code={lang} /></span>)
}
