// The character limit of a generic XML file as a dialog of its own, for the
// New project wizard: asked at upload, where no other upload dialog opens,
// and from the file's row while the project is a draft. The project page asks
// inside its upload dialog.
//
// Access: managers, like the upload and the project page.

import { useState } from 'react'

import type { XMLLimit, XMLLimitCandidate } from '@/api'
import type { XMLLimitAnswer, XMLLimitQuestion } from '@/hooks/useUploadQueue'
import { NO_XML_LIMIT } from '@/lib/xml-limit'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { XMLLimitField, XMLLimitInfo } from './XMLLimitField'

export interface XMLLimitDialogProps {
  open: boolean
  /** Closing without a choice. */
  onCancel: () => void
  fileName: string
  description: string
  candidates: XMLLimitCandidate[]
  /** The limit the file is read with, or the suggestion for a new upload. */
  initial: XMLLimit
  pending?: boolean
  submitLabel: string
  onSubmit: (limit: XMLLimit) => void
}

export function XMLLimitDialog({ open, onCancel, pending = false, ...props }: XMLLimitDialogProps) {
  return (
    <Dialog open={open} onOpenChange={o => { if (!o) onCancel() }} keepOpen={pending}>
      {/* The title's info icon would be focused first and show its tooltip by itself. */}
      <DialogContent className="sm:max-w-md" initialFocus={false} data-testid="xml-limit-dialog">
        {/* Mounted per opening, so the choice starts from `initial` each time. */}
        {open && <LimitForm {...props} pending={pending} onCancel={onCancel} />}
      </DialogContent>
    </Dialog>
  )
}

function LimitForm({
  fileName, description, candidates, initial, pending, submitLabel, onSubmit, onCancel,
}: Omit<XMLLimitDialogProps, 'open'> & { pending: boolean }) {
  const [limit, setLimit] = useState<XMLLimit>(initial)

  return (
    <>
      <DialogHeader>
        <DialogTitle className="flex items-center gap-1.5">
          Character limit
          <XMLLimitInfo />
        </DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>

      <XMLLimitField fileName={fileName} candidates={candidates} value={limit} onChange={setLimit} disabled={pending} />

      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={pending}>Cancel</Button>
        <Button onClick={() => onSubmit(limit)} disabled={pending} data-testid="xml-limit-submit">
          {submitLabel}
        </Button>
      </DialogFooter>
    </>
  )
}

/** The upload queue's question for an .xml with a likely character limit. */
export function UploadXMLLimitQuestion({ question, onAnswer }: {
  question: XMLLimitQuestion | null
  onAnswer: (answer: XMLLimitAnswer) => void
}) {
  if (!question) return null
  return (
    <XMLLimitDialog
      open
      onCancel={() => onAnswer('skip')}
      fileName={question.file.name}
      description={`${question.file.name} may store a character limit for its texts.`}
      candidates={question.inspection.candidates}
      initial={question.inspection.suggested ?? NO_XML_LIMIT}
      submitLabel="Upload"
      onSubmit={onAnswer}
    />
  )
}
