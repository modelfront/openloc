// An input method (Japanese, Chinese, Korean…) uses Enter to confirm a word.
// That Enter must not submit the field it types in.

import type { KeyboardEvent } from 'react'

/** Whether this key press belongs to an input method's composition. Safari
 *  ends the composition before the Enter that confirms the word, so only
 *  keyCode 229 marks that Enter there. */
export const isComposingKey = (e: KeyboardEvent) => e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229
