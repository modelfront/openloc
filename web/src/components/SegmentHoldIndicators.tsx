import { Lock, UserPen, type LucideIcon } from 'lucide-react'
import { Chip, type ChipColor } from '@/components/ui/chip'
import { SectionInfo } from '@/components/ui/section-info'

// Why a row is read-only for this user: another user has the segment open in
// the editor (a segment hold, until they move on), or the row is outside the
// user's open part of a split task. Each shows a small icon in the row's #
// cell and, on the open row, a chip above its editor.

const heldText = (name: string) => `${name} is editing this segment`

function RowIcon({ label, icon, tone, testId }: { label: string; icon: LucideIcon; tone: 'amber' | 'muted'; testId: string }) {
  return (
    <SectionInfo tone={tone} size="sm" icon={icon} label={label} data-testid={testId}>
      {label}
    </SectionInfo>
  )
}

function RowNotice({ label, icon: Icon, color, testId }: { label: string; icon: LucideIcon; color: ChipColor; testId: string }) {
  return (
    <div className="mb-1.5">
      <Chip color={color} icon={<Icon />} data-testid={testId}>
        {label}
      </Chip>
    </div>
  )
}

/** Small icon in the row's # cell, with the holder's name on hover and focus. */
export function SegmentHeldIcon({ name }: { name: string }) {
  return <RowIcon label={heldText(name)} icon={UserPen} tone="amber" testId="segment-held-icon" />
}

/** Notice above the active row's editor. */
export function SegmentHeldNotice({ name }: { name: string }) {
  return <RowNotice label={heldText(name)} icon={UserPen} color="yellow" testId="segment-held-notice" />
}

/** Small lock in the # cell of a row outside the user's open part. */
export function SegmentPartIcon({ reason }: { reason: string }) {
  return <RowIcon label={reason} icon={Lock} tone="muted" testId="segment-part-icon" />
}

/** Notice above the editor of an open row outside the user's open part. */
export function SegmentPartNotice({ reason }: { reason: string }) {
  return <RowNotice label={reason} icon={Lock} color="grey" testId="segment-part-notice" />
}
