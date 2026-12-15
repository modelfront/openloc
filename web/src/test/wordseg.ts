// Loads the word segmenter in vitest from the same file the app ships
// (internal/wordseg/wordseg.wasm), read from disk: jsdom has no server to
// fetch the asset URL from. Each test file has its own module registry, so a
// file that never calls this sees the segmenter not loaded yet.

import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { loadWordSeg } from '../lib/word-boundary'

export const WORDSEG_WASM_PATH = join(__dirname, '../../../internal/wordseg/wordseg.wasm')

export async function loadWordSegFromDisk(): Promise<void> {
  if (!(await loadWordSeg(readFileSync(WORDSEG_WASM_PATH)))) throw new Error('the word segmenter did not load')
}
