import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { StoreTermsConsent, STORE_TERMS_NAME } from './StoreTermsConsent'

/**
 * Asks for the yes to the Store Terms before the organization's first
 * install from the Store. `open` false keeps it closed; the box starts
 * unticked each time it opens.
 */
export function StoreTermsDialog({ open, markdown, actionLabel, pending, onCancel, onAccept }: {
  open: boolean
  markdown: string
  /** The button that accepts and goes on, e.g. "Accept and add". */
  actionLabel: string
  pending: boolean
  onCancel: () => void
  onAccept: () => void
}) {
  const [checked, setChecked] = useState(false)
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setChecked(false)
  }
  return (
    <Dialog open={open} onOpenChange={o => { if (!o) onCancel() }} keepOpen={pending}>
      <DialogContent className="sm:max-w-xl" aria-describedby={undefined} data-testid="store-terms-dialog">
        <DialogHeader>
          <DialogTitle>{STORE_TERMS_NAME}</DialogTitle>
        </DialogHeader>
        <StoreTermsConsent markdown={markdown} checked={checked} onChange={setChecked} />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onCancel} disabled={pending}>Cancel</Button>
          <Button type="button" loading={pending} disabled={!checked} disabledReason="Tick the box first."
            onClick={onAccept} data-testid="store-terms-dialog-accept">
            {actionLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
