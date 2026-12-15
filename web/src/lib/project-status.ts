import type { ProjectStatus } from '@/api'
import type { ChipColor } from '@/components/ui/chip'

// The canonical status text + colour tables. A read-only status renders as
// `<Chip color={STATUS_COLORS[s]}>{STATUS_LABELS[s]}</Chip>` at the call site,
// so a PM reads state by colour wherever a status is shown. The select itself
// offers labels only.
//
// Display labels (Title Case). Stored values stay snake_case (matches DB enum).
export const STATUS_LABELS: Record<ProjectStatus, string> = {
  draft: 'Draft',
  in_progress: 'In progress',
  completed: 'Completed',
  on_hold: 'On hold',
}

export const STATUS_COLORS: Record<ProjectStatus, ChipColor> = {
  draft: 'grey',
  in_progress: 'blue',
  completed: 'green',
  on_hold: 'red',
}

// Archived is not a status: an archived project keeps its own. The project
// list's Status filter offers it after the statuses, as a chip like theirs;
// ProjectArchivedChip marks an archived project with the same text and colour.
export const ARCHIVED_LABEL = 'Archived'
export const ARCHIVED_COLOR: ChipColor = 'grey'
