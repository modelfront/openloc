import ConfirmDialog from '@/components/ConfirmDialog'
import type { JoinWarning } from '@/hooks/useSegmentSplitJoin'

/** The warning before a join of two paragraphs, which changes the layout of
 *  the translated file. */
export function JoinParagraphsDialog({ warning }: { warning: JoinWarning }) {
  return (
    <ConfirmDialog
      open={warning.open}
      onOpenChange={warning.onOpenChange}
      title="Join two paragraphs?"
      description="This joins two paragraphs into one in the translated file."
      actionLabel="Join"
      variant="default"
      onConfirm={warning.onConfirm}
      testId="join-paragraphs-confirm"
    />
  )
}
