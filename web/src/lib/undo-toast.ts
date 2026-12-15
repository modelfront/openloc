/** How long a toast that offers Undo stays on screen, so there is time to
 *  read it and press Undo. */
export const UNDO_TOAST_MS = 10_000

/** The options of a toast that offers Undo. */
export const undoToast = (onUndo: () => void) => ({
  duration: UNDO_TOAST_MS,
  action: { label: 'Undo', onClick: onUndo },
})
