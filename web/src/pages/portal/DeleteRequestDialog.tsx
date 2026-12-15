import ConfirmDialog from '@/components/ConfirmDialog'

/** The confirm step before a request and its files are deleted; the caller
 *  runs the delete, so its own button can show it is busy. */
export function DeleteRequestDialog({ name, open, onOpenChange, onConfirm, testId }: {
  name: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
  testId: string
}) {
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Delete project "${name}"?`}
      description="Its files and their translations are deleted."
      actionLabel="Delete"
      variant="destructive"
      onConfirm={() => { onConfirm(); onOpenChange(false) }}
      testId={`${testId}-confirm`}
    />
  )
}
