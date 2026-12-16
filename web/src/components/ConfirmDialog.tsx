import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import type { MouseEvent, ReactNode } from 'react'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: string
  /** Shown under the description, e.g. a list of what the action affects. */
  details?: ReactNode
  actionLabel?: string
  cancelLabel?: string
  // 'destructive' by default (delete confirms). Pass 'default' for positive
  // actions like Complete that warn before proceeding but aren't destructive.
  variant?: 'destructive' | 'default'
  onConfirm: () => void
  /** A second way to go ahead, shown as an outline button before the action. */
  secondaryAction?: { label: string; onConfirm: () => void }
  /** `data-testid` on the confirm button. */
  testId?: string
  /** `wide` for details that list several items; three buttons are always wide. */
  size?: 'default' | 'wide'
}

export default function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  details,
  actionLabel = 'Delete',
  cancelLabel = 'Cancel',
  variant = 'destructive',
  onConfirm,
  secondaryAction,
  testId,
  size = 'default',
}: Props) {
  // The buttons stay clickable while the dialog fades out, so the second
  // click of a double click lands on a closed dialog: it must not run the
  // action again. stopPropagation also on the button itself, in case
  // AlertDialogContent ever lets events through.
  const once = (run: () => void) => (e: MouseEvent) => {
    e.stopPropagation()
    if (!open) return
    run()
    onOpenChange(false)
  }
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent
        // Three buttons, or a list in the details, need more room than the
        // default width.
        className={secondaryAction || size === 'wide' ? 'data-[size=default]:sm:max-w-lg' : undefined}
        // Outside click cancels; Base UI AlertDialog is
        // non-dismissible by default.
        onBackdropClick={() => onOpenChange(false)}
        // React events from the portaled dialog bubble up the React
        // component tree (NOT the DOM tree), so inside a clickable wrapper
        // like the project-row <Link> any click in the dialog would trigger
        // that wrapper's navigation. Dialogs never bleed events to parents.
        onClick={(e) => e.stopPropagation()}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
          {/* The header's grid sizes a child to its content: without a width
              of its own, one long unbreakable line (a file name) carries the
              details past the dialog's edge. */}
          {details && <div className="w-full min-w-0 text-sm text-muted-foreground">{details}</div>}
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{cancelLabel}</AlertDialogCancel>
          {secondaryAction && (
            <AlertDialogAction
              variant="outline"
              onClick={once(secondaryAction.onConfirm)}
            >
              {secondaryAction.label}
            </AlertDialogAction>
          )}
          <AlertDialogAction
            variant={variant}
            data-testid={testId}
            onClick={once(onConfirm)}
          >
            {actionLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
