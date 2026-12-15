/**
 * Resolves once Tiptap has destroyed every editor unmounted before the call.
 * useEditor destroys an unmounted editor on its own 1 ms timer, and the
 * destroy reads `window`. An editor unmounted at the end of a file's last test
 * would otherwise be destroyed after jsdom is torn down, which throws
 * "ReferenceError: window is not defined", blamed on whichever file ran last.
 */
export function waitForEditorDestroys(): Promise<void> {
  return new Promise(resolve => setTimeout(resolve, 10))
}
