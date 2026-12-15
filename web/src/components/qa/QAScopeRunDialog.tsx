import { useState } from 'react'
import { QAScopeFields } from '@/components/qa/QAScopeFields'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { normalizeQAScope, type QAScope } from '@/lib/qa-scope'

/**
 * Run QA once with a scope of its own. Each opening starts from the QA
 * profile's scope; the profile never changes.
 */
export function QAScopeRunDialog({ open, profileScope, onRun, onClose }: {
  open: boolean
  profileScope: QAScope | undefined
  onRun: (scope: QAScope) => void
  onClose: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={next => { if (!next) onClose() }}>
      <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-md" data-testid="qa-scope-run-dialog">
        <DialogHeader>
          <DialogTitle>Run QA on a custom scope</DialogTitle>
          <DialogDescription>
            For this run only; the QA profile keeps its scope. Findings on segments left out are kept, hidden until the next Run QA.
          </DialogDescription>
        </DialogHeader>
        {open && <RunScopeForm profileScope={profileScope} onRun={scope => { onRun(scope); onClose() }} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  )
}

/** Mounted per opening, so it starts from the profile's scope each time. */
function RunScopeForm({ profileScope, onRun, onClose }: {
  profileScope: QAScope | undefined
  onRun: (scope: QAScope) => void
  onClose: () => void
}) {
  const [value, setValue] = useState<QAScope>(() => normalizeQAScope(profileScope))
  return (
    <>
      {/* The boxes scroll in a short window; the title and the buttons stay in view. */}
      <div className="-mx-2 min-h-0 flex-1 overflow-y-auto px-2">
        <QAScopeFields value={value} onChange={setValue} testId="qa-run-scope" />
      </div>
      <DialogFooter className="mt-2">
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="button" onClick={() => onRun(value)} data-testid="qa-run-scope-submit">Run QA</Button>
      </DialogFooter>
    </>
  )
}
