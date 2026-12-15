// DownloadMenu — the one download affordance in the app.
//
// Mounted in three places, all with the same five choices:
//   - the bulk-action bar (acts on the checkbox selection)
//   - each file row on the Files tab (acts on that file's jobs — discoverable
//     without selecting anything first), as an icon like the row's other actions
//   - the CAT editor toolbar (acts on the open job)
//
// A view task's selection bar (ViewTaskActionsBar) offers its bilingual
// choices only, from DOWNLOAD_OPTIONS: a task holds some segments of its
// files, never a whole deliverable or upload.
//
// Eligibility: the deliverable
// needs at least one translated segment; the bilingual XLIFF and SDLXLIFF and
// the Word and Excel review files only need segments to exist (their whole
// point is handing rows to someone outside OpenLoc). The source file is
// always available.
//
// Transport is decided in api/download.ts: one item → the single-item GET
// (linguist-reachable), several → one ZIP from the manager-gated project
// endpoint. That's why the editor's menu works for vendors.

import type { ComponentProps } from 'react'
import { FileCheck2, FileCode, FilePenLine, FileSpreadsheet, FileText, Languages, type LucideIcon } from 'lucide-react'

import { downloadFiles, isReviewFormat, type DownloadKind, type Job } from '../../api'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import type { Button } from '../ui/button'
import { DownloadOptionsMenu } from '../ui/download-options-menu'

interface Props {
  projectId: number
  /** Jobs in scope — the selection, a file group's jobs, or the open job. */
  jobs: Job[]
  /** Files in scope for the source-file option (deduped internally). */
  fileIds: number[]
  size?: 'xs' | 'sm'
  variant?: 'outline' | 'default' | 'ghost'
  /** Text colour at rest and on hover; `muted` matches the icon actions
   *  beside it in a table row. Set both — a `color` alone loses its hover
   *  colour in dark mode. */
  color?: ComponentProps<typeof Button>['color']
  hoverColor?: ComponentProps<typeof Button>['hoverColor']
  /** Prefix for data-testids, so the three mount points stay addressable. */
  testidPrefix?: string
  /** An icon button with a tooltip instead of icon + label, for a table row's
   *  actions beside other icon buttons. */
  iconOnly?: boolean
}

/** A job whose deliverable can be rebuilt — at least one segment has a
 *  translation. Approval is no gate: it starts over at each workflow step,
 *  while the export writes every translated segment. */
const hasDeliverable = (j: Job) => j.counts.total - j.counts.untranslated > 0
/** A job with segments at all — enough for a bilingual hand-off. */
const hasSegments = (j: Job) => j.counts.total > 0
/** The downloads that carry chosen segments: a filtered view task has these only. */
export type BilingualDownloadKind = 'xliff' | 'sdlxliff' | 'review_docx' | 'review_xlsx'

/** The kinds that hand the segments to someone outside OpenLoc. */
export const isBilingualDownload = (kind: DownloadKind): kind is BilingualDownloadKind =>
  kind === 'xliff' || kind === 'sdlxliff' || isReviewFormat(kind)
/** The files a translated-file download returns: one per job, except a
 *  multilingual workbook, whose languages come back together in one file. */
function deliverableCount(jobs: Job[]): number {
  const multilingual = new Set(jobs.filter(j => j.file_multilingual).map(j => j.file_id))
  return jobs.filter(j => !j.file_multilingual).length + multilingual.size
}

export function DownloadMenu({
  projectId,
  jobs,
  fileIds,
  size = 'xs',
  variant = 'outline',
  color,
  hoverColor,
  testidPrefix = 'download',
  iconOnly = false,
}: Props) {
  const deliverableJobs = jobs.filter(hasDeliverable)
  const bilingualJobs = jobs.filter(hasSegments)
  const uniqueFileIds = [...new Set(fileIds)]

  const download = useMutationWithToast<DownloadKind, DownloadKind>({
    mutationFn: async (kind) => {
      await downloadFiles(projectId, kind, {
        jobIds: (isBilingualDownload(kind) ? bilingualJobs : deliverableJobs).map(j => j.id),
        fileIds: uniqueFileIds,
      })
      return kind
    },
    successMessage: (kind) => `${DOWNLOAD_OPTIONS.find(o => o.kind === kind)!.label} downloaded`,
    errorMessage: 'Download failed',
  })

  const counts: Record<DownloadKind, number> = {
    source: deliverableCount(deliverableJobs),
    xliff: bilingualJobs.length,
    sdlxliff: bilingualJobs.length,
    review_docx: bilingualJobs.length,
    review_xlsx: bilingualJobs.length,
    original: uniqueFileIds.length,
  }

  return (
    <DownloadOptionsMenu
      options={DOWNLOAD_OPTIONS.map(opt => {
        const n = counts[opt.kind]
        return {
          id: opt.kind,
          label: `${n > 1 ? opt.pluralLabel : opt.label}${n > 1 ? ` (${n})` : ''}`,
          hint: n === 0 ? opt.emptyHint : n > 1 ? `${opt.hint} · one .zip` : opt.hint,
          icon: opt.icon,
          disabled: n === 0,
          testId: `${testidPrefix}-${opt.kind}`,
        }
      })}
      onSelect={kind => download.mutate(kind)}
      busy={download.isPending}
      disabled={jobs.length + uniqueFileIds.length === 0}
      size={size}
      variant={variant}
      color={color}
      hoverColor={hoverColor}
      iconOnly={iconOnly}
      testId={`${testidPrefix}-btn`}
    />
  )
}

export interface DownloadKindOption {
  kind: DownloadKind
  label: string
  pluralLabel: string
  hint: string
  /** Shown instead of `hint` when nothing in scope qualifies. */
  emptyHint: string
  // `hint` is deliberately number-neutral ("Exactly as uploaded", not "The
  // file exactly as uploaded") — it renders unchanged next to a count of 1
  // or 12, so no plural variant is needed.
  icon: LucideIcon
}

export const DOWNLOAD_OPTIONS: DownloadKindOption[] = [
  {
    kind: 'source',
    label: 'Translated file',
    pluralLabel: 'Translated files',
    hint: 'Deliverable, in the original format',
    emptyHint: 'No approved segments yet',
    icon: FileCheck2,
  },
  {
    kind: 'xliff',
    label: 'Bilingual XLIFF',
    pluralLabel: 'Bilingual XLIFFs',
    hint: 'For other CAT tools',
    emptyHint: 'No segments to export',
    icon: Languages,
  },
  {
    kind: 'sdlxliff',
    label: 'Bilingual SDLXLIFF',
    pluralLabel: 'Bilingual SDLXLIFFs',
    hint: 'For Trados',
    emptyHint: 'No segments to export',
    icon: FileCode,
  },
  {
    kind: 'review_docx',
    label: 'Review file (Word)',
    pluralLabel: 'Review files (Word)',
    hint: 'For a reviewer without a CAT tool',
    emptyHint: 'No segments to export',
    icon: FilePenLine,
  },
  {
    kind: 'review_xlsx',
    label: 'Review file (Excel)',
    pluralLabel: 'Review files (Excel)',
    hint: 'For a reviewer who works in Excel',
    emptyHint: 'No segments to export',
    icon: FileSpreadsheet,
  },
  {
    kind: 'original',
    label: 'Source file',
    pluralLabel: 'Source files',
    hint: 'Exactly as uploaded',
    emptyHint: 'No file selected',
    icon: FileText,
  },
]

export default DownloadMenu
