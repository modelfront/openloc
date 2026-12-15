import { useState } from 'react'
import { Download, ListChecks } from 'lucide-react'
import { QAScopeRunDialog } from '@/components/qa/QAScopeRunDialog'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { SplitButton } from '@/components/ui/split-button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useSpellLanguageNote } from '@/hooks/useSpellLanguageNote'
import { spellCheckOffReason } from '@/lib/spellcheck-language'
import { NO_QA_PROFILE_REASON, qaButtonLabel } from '@/lib/qa-findings'
import type { QAReport } from '@/api'
import type { QAScope } from '@/lib/qa-scope'

/** One toolbar tool button: off with the reason on hover when `offReason`
 *  is set, otherwise with its tooltip. */
function ToolButton({ testId, label, tooltip, offReason, disabled, onClick }: {
  testId: string
  label: string
  tooltip: string
  offReason?: string | null
  disabled: boolean
  onClick: () => void
}) {
  if (offReason) {
    return (
      <Button data-testid={testId} disabled disabledReason={offReason} variant="outline" size="sm">
        {label}
      </Button>
    )
  }
  return (
    <Tooltip>
      <TooltipTrigger render={
        <Button data-testid={testId} onClick={onClick} disabled={disabled} variant="outline" size="sm" />
      }>
        {label}
      </TooltipTrigger>
      <TooltipContent>{tooltip}</TooltipContent>
    </Tooltip>
  )
}

/**
 * The toolbar's Spell check button: opens the review dialog. Before it, a quiet
 * note once a check has shown the target language is checked with a more
 * general dictionary, or not at all; then the button is off with the same reason.
 */
export function SpellCheckButton({ language, disabled, onClick }: {
  /** The target language, for the note. */
  language: string | undefined
  disabled: boolean
  onClick: () => void
}) {
  const note = useSpellLanguageNote(language)
  return (
    <>
      {note && (
        <span className="self-center text-xs text-muted-foreground" data-testid="spellcheck-language-note">
          {note.text}
        </span>
      )}
      <ToolButton
        testId="open-spellcheck"
        label="Spell check"
        tooltip="Review spelling one error at a time, with replace all and ignore all"
        offReason={spellCheckOffReason(note)}
        disabled={disabled}
        onClick={onClick}
      />
    </>
  )
}

/**
 * The toolbar's Run QA split button, with the open findings' count. The
 * chevron opens Run QA on a custom scope (this run only, starting from the QA
 * profile's scope) and Download QA report: runs QA on every segment, then
 * downloads the findings as one HTML page. All are off while the project has
 * no QA profile, and while a run or an export is running. Without onExport
 * (no download allowed) the report item is left out.
 */
export function RunQAButton({ report, running, exporting, disabled, onRun, onExport }: {
  report: QAReport | undefined
  running: boolean
  exporting: boolean
  disabled: boolean
  /** Runs QA on every segment: in the QA profile's scope, or in `scope`. */
  onRun: (scope?: QAScope) => void
  onExport?: () => void
}) {
  const [scopeOpen, setScopeOpen] = useState(false)
  const offReason = report?.profile_assigned === false ? NO_QA_PROFILE_REASON : undefined
  return (
    <>
    <SplitButton
      testId="run-qa-btn"
      menuTestId="qa-menu-btn"
      groupLabel="Quality assurance"
      label={exporting ? 'Exporting...' : qaButtonLabel(running, report?.summary)}
      tooltip="Run quality checks on all segments (tags, numbers, terminology, punctuation)"
      onClick={() => onRun()}
      disabled={!!offReason || running || exporting || disabled}
      disabledReason={offReason}
      menuLabel="More QA actions"
      menuBusy={exporting}
      menuClassName="max-w-80"
    >
      <DropdownMenuItem
        data-testid="run-qa-scope-item"
        onClick={() => setScopeOpen(true)}
        description="Choose which segments this run checks. The QA profile keeps its scope."
      >
        <ListChecks className="size-4 text-gray-400 dark:text-gray-500" />
        Run QA on a custom scope
      </DropdownMenuItem>
      {onExport && (
        <DropdownMenuItem
          data-testid="export-qa-report-item"
          onClick={onExport}
          description="Runs QA, then downloads every finding, active and ignored, as one HTML page."
        >
          <Download className="size-4 text-gray-400 dark:text-gray-500" />
          Download QA report
        </DropdownMenuItem>
      )}
    </SplitButton>
    <QAScopeRunDialog open={scopeOpen} profileScope={report?.profile_scope} onRun={onRun} onClose={() => setScopeOpen(false)} />
    </>
  )
}
