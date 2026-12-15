import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { listenerErrors, pressDocument } from '@/test/document-press'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogHeader,
  AlertDialogTitle,
} from './alert-dialog'

// Firefox targets a press on the page scrollbar at the document itself. An
// alert dialog never closes on an outside press, so such a press must leave it
// open and must not reach the outside-press check that crashes on a document
// target.
describe('AlertDialog outside press targeting the document', () => {
  it('stays open and does not crash', () => {
    const onOpenChange = vi.fn()
    render(
      <AlertDialog open onOpenChange={onOpenChange}>
        <AlertDialogContent data-testid="popup">
          <AlertDialogHeader>
            <AlertDialogTitle>Delete project?</AlertDialogTitle>
            <AlertDialogDescription>This cannot be undone.</AlertDialogDescription>
          </AlertDialogHeader>
        </AlertDialogContent>
      </AlertDialog>
    )

    const errors = listenerErrors(pressDocument)

    expect(errors).toEqual([])
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.getByTestId('popup')).toBeInTheDocument()
  })
})
