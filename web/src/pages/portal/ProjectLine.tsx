import { useId, useState, type MouseEvent, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getMe, type PortalFileResult, type PortalRequest } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useDeletePortalRequest, useRenamePortalRequest } from '@/hooks/usePortal'
import { useRefreshOnReturn } from '@/hooks/useRefreshOnReturn'
import { downloadBlocked, fileDone, portalMayEdit, portalStatusChip, requestTotalWords } from '@/lib/portal'
import { translateOnly } from '@/lib/portal-host'
import { formatRecent } from '@/lib/datetime-format'
import { cn } from '@/lib/utils'
import { Chip } from '@/components/ui/chip'
import { CountMeta } from '@/components/ui/count-meta'
import { DotSeparator } from '@/components/ui/dot-separator'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { FitList } from '@/components/ui/fit-list'
import { LanguagePair } from '@/components/ui/language-code'
import { TruncatedText } from '@/components/ui/truncated-text'
import { EditableTitle } from '@/components/list/EditableTitle'
import { DownloadAllButton } from './DownloadAllButton'
import { DownloadButton, LanguageRow, portalCols, translatedFileName } from './LanguageRow'
import { ProjectMenu } from './ProjectMenu'
import { DeleteRequestDialog } from './DeleteRequestDialog'

/**
 * Where a project's line shows: the card of a request just sent (`current`)
 * or a line of Recent projects (`history`). Both read the same; history shows
 * the age instead of "Completed" and a Download icon instead of the words.
 */
export type ProjectPlace = 'current' | 'history'

/** The test ids of one project's line: `portal-result-<part>` on the card,
 *  `portal-recent-<part>-<id>` in Recent projects. */
export function projectTestId(place: ProjectPlace, id: number, part: string): string {
  return place === 'current' ? `portal-result-${part}` : `portal-recent-${part}-${id}`
}

/** A click on the line itself, not on a control inside it (the arrow, a
 *  button, a link, the name field), nor one passed up through React from a
 *  menu or dialog rendered elsewhere in the page. */
function lineClick(e: MouseEvent<HTMLElement>): boolean {
  if (!e.currentTarget.contains(e.target as Node)) return false
  return !(e.target as HTMLElement).closest('button, a, input')
}

/**
 * One project on one line: its files' names (or the name the user gave it),
 * its words over every language, how many files and languages, its state,
 * Download, and Open project, Rename and Delete in its ⋯ menu. The whole
 * line opens it: the languages, then each file. On a phone the actions wrap
 * under the name.
 */
export function ProjectLine({ req, place, open, onToggle, onDeleted }: {
  req: PortalRequest
  place: ProjectPlace
  open: boolean
  onToggle: () => void
  onDeleted: () => void
}) {
  const [renaming, setRenaming] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const rename = useRenamePortalRequest()
  const remove = useDeletePortalRequest(onDeleted)
  const tid = (part: string) => projectTestId(place, req.id, part)
  const bodyId = useId()
  const names = req.files.map(f => f.name)
  const showFiles = !renaming && !req.renamed && names.length > 0
  const status = portalStatusChip(req.status)
  const words = requestTotalWords(req)
  return (
    <>
      <div
        className="flex cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
        onClick={e => { if (lineClick(e)) onToggle() }}
        data-testid={place === 'history' ? `portal-recent-${req.id}` : 'portal-result-line'}
      >
        <span className={cn(portalCols.lead, 'flex justify-center')}>
          <DisclosureToggle open={open} onToggle={onToggle} controls={open ? bodyId : undefined} variant="row" data-testid={tid('toggle')}>
            <span className="sr-only">{open ? `Hide the files of ${req.name}` : `Show the files of ${req.name}`}</span>
          </DisclosureToggle>
        </span>
        <div className="min-w-32 flex-1 text-sm font-medium" data-testid={tid('name')}>
          {showFiles ? <FitList items={names} /> : (
            <EditableTitle
              name={req.name}
              onRename={name => rename.mutate({ id: req.id, name })}
              editing={renaming}
              onEditingChange={setRenaming}
              className="text-sm font-medium"
              fieldClassName="text-sm font-medium w-full"
              fieldLabel="Project name"
            />
          )}
        </div>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums" data-testid={tid('meta')}>
          {words > 0 && <><span data-testid={tid('words')}><CountMeta items={[{ count: words, noun: 'word' }]} /></span><DotSeparator /></>}
          {filesTimesLanguages(req.files.length, req.target_languages.length)}
          {place === 'current' && req.status !== 'running' && req.tm_percent > 0 && (
            <><DotSeparator /><span data-testid={tid('tm')}>{req.tm_percent}% from translation memory</span></>
          )}
        </span>
        <span className={portalCols.status}>
          {place === 'history' && req.status === 'done'
            ? <span className="text-xs text-muted-foreground">{formatRecent(req.created_at)}</span>
            : <Chip color={status.color}>{status.label}</Chip>}
        </span>
        <div className={portalCols.tail}>
          <span className={place === 'history' ? portalCols.download : undefined}><RequestDownload req={req} place={place} /></span>
          <span className={portalCols.edit} aria-hidden />
          <ProjectMenu
            id={req.id}
            name={req.name}
            openProject={!translateOnly(me.data?.role)}
            onRename={() => setRenaming(true)}
            onDelete={() => setConfirming(true)}
            deleting={remove.isPending}
            testId={tid('menu')}
          />
        </div>
      </div>
      <DeleteRequestDialog name={req.name} open={confirming} onOpenChange={setConfirming} onConfirm={() => remove.mutate(req.id)} testId={tid('delete')} />
      {open && <ProjectBody req={req} id={bodyId} />}
    </>
  )
}

/** "3 files × 2 languages". */
export function filesTimesLanguages(files: number, languages: number): string {
  return `${files} ${files === 1 ? 'file' : 'files'} × ${languages} ${languages === 1 ? 'language' : 'languages'}`
}

/**
 * Download for the whole project: one file in one language downloads as it
 * is, more as one zip. Shown while it runs too, disabled until every
 * translation is finished. On the card it says what it does; in Recent
 * projects it is an icon.
 */
function RequestDownload({ req, place }: { req: PortalRequest; place: ProjectPlace }) {
  const file = req.files.length === 1 ? req.files[0] : undefined
  const lang = file?.languages.length === 1 ? file.languages[0] : undefined
  const iconOnly = place === 'history'
  if (file && lang) {
    const name = translatedFileName(file.name, lang.language)
    return (
      <DownloadButton
        requestId={req.id} fileId={file.id} lang={lang.language} label={`Download ${name}`}
        text={iconOnly ? undefined : 'Download'}
        disabledReason={downloadBlocked(lang.status)}
        testId={projectTestId(place, req.id, 'download')}
      />
    )
  }
  if (req.files.length === 0) return null
  return (
    <DownloadAllButton
      ids={[req.id]}
      status={req.status}
      label={iconOnly ? `Download all of ${req.name}` : undefined}
      testId={projectTestId(place, req.id, 'download-all')}
    />
  )
}

/**
 * An open project: its languages, then each file, closed, with its state.
 * A project of one file shows that file's languages at once. The editor
 * opens in its own tab, so the Portal page stays; coming back asks for the
 * user's requests again (edits reopen the language).
 */
export function ProjectBody({ req, id }: { req: PortalRequest; id?: string }) {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const mayEdit = portalMayEdit(me.data?.role)
  const queryClient = useQueryClient()
  const refreshOnReturn = useRefreshOnReturn(() => {
    queryClient.invalidateQueries({ queryKey: queryKeys.portal.requests })
  })
  const rows = (file: PortalFileResult, indent: boolean) => file.languages.map(l => (
    <LanguageRow key={l.language} requestId={req.id} fileId={file.id} fileName={file.name} result={l} mayEdit={mayEdit} onOpenEditor={refreshOnReturn} indent={indent} />
  ))
  const only = req.files.length === 1 ? req.files[0] : undefined
  return (
    <div id={id} className="border-t bg-muted/30 px-3 py-2" data-testid="portal-project-body">
      {only ? rows(only, false) : (
        <>
          <Lead>
            <LanguagePair source={req.source_language} targets={req.target_languages} className="text-gray-500 dark:text-gray-400" data-testid="portal-project-languages" />
          </Lead>
          {req.files.map(f => <FileRow key={f.id} file={f}>{rows(f, true)}</FileRow>)}
        </>
      )}
    </div>
  )
}

/** A line whose content starts after the lead column, as a file's name does. */
function Lead({ children }: { children: ReactNode }) {
  return (
    <div className="flex items-center gap-x-3 py-1">
      <span className={cn(portalCols.lead, 'max-md:hidden')} aria-hidden />
      {children}
    </div>
  )
}

/**
 * One file of an open project, closed until clicked: its name, words and
 * state. "Completed" shows once every language of it is finished; until then
 * the file shows the state of the language holding it up.
 */
function FileRow({ file, children }: { file: PortalFileResult; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const bodyId = useId()
  const chip = fileChip(file)
  return (
    <div data-testid="portal-result-file">
      <div className="flex cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 py-1" onClick={e => { if (lineClick(e)) setOpen(o => !o) }}>
        <span className={cn(portalCols.lead, 'flex justify-center')}>
          <DisclosureToggle open={open} onToggle={() => setOpen(o => !o)} controls={open ? bodyId : undefined} variant="row" data-testid={`portal-file-toggle-${file.id}`}>
            <span className="sr-only">{open ? `Hide the languages of ${file.name}` : `Show the languages of ${file.name}`}</span>
          </DisclosureToggle>
        </span>
        <TruncatedText className="min-w-0 flex-1 text-sm">{file.name}</TruncatedText>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
          {file.word_count > 0 && <CountMeta items={[{ count: file.word_count, noun: 'word' }]} />}
          {file.tm_percent > 0 && file.languages.every(l => l.status !== 'running') && (
            <>{file.word_count > 0 && <DotSeparator />}{file.tm_percent}% from translation memory</>
          )}
        </span>
        <span className={portalCols.status}>{chip && <Chip color={chip.color} data-testid={`portal-file-status-${file.id}`}>{chip.label}</Chip>}</span>
        <span className={cn(portalCols.tail, 'max-md:hidden')} aria-hidden>
          <span className={portalCols.download} /><span className={portalCols.edit} /><span className={portalCols.menu} />
        </span>
      </div>
      {open && <div id={bodyId}>{children}</div>}
    </div>
  )
}

/** A file's state: Completed when every language is, else the first of
 *  failed, editing, running found among its languages. */
function fileChip(file: PortalFileResult) {
  if (fileDone(file)) return portalStatusChip('done')
  for (const s of ['failed', 'editing', 'running'] as const) {
    if (file.languages.some(l => l.status === s)) return portalStatusChip(s)
  }
  return undefined
}
