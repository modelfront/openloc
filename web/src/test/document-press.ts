import { act, fireEvent } from '@testing-library/react'

/**
 * Collects the errors thrown inside DOM event listeners while `run` executes.
 * jsdom does not rethrow those: it reports them as an `error` event on
 * `window`, so a crash in a document-level listener would otherwise only show
 * up as console noise while the assertions keep passing.
 */
export function listenerErrors(run: () => void): unknown[] {
  const errors: unknown[] = []
  const onError = (event: ErrorEvent) => {
    errors.push(event.error)
    event.preventDefault()
  }
  window.addEventListener('error', onError)
  try {
    act(run)
  } finally {
    window.removeEventListener('error', onError)
  }
  return errors
}

/**
 * A full press (down, up, click) whose target is the document itself, which
 * is how Firefox reports a press on the page scrollbar.
 */
export function pressDocument() {
  fireEvent.pointerDown(document, { button: 0, pointerType: 'mouse' })
  fireEvent.mouseDown(document, { button: 0 })
  fireEvent.pointerUp(document, { button: 0, pointerType: 'mouse' })
  fireEvent.mouseUp(document, { button: 0 })
  fireEvent.click(document, { button: 0 })
}
