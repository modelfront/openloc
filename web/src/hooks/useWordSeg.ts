import { useEffect, useSyncExternalStore } from 'react'
import { isWordSegReady, loadWordSeg, requestWordSegFor, subscribeWordSeg, usesNoSpaceScript } from '../lib/word-boundary'

const noSubscription = () => () => {}

/**
 * Whether the word segmenter (lib/word-boundary.ts) is loaded. The component
 * re-renders when it becomes ready — a memoized one too, whatever its props
 * comparator says — so term states computed during render catch up. With
 * `enabled` false it does not subscribe (an inactive row that shows no term
 * state).
 */
export function useWordSegReady(enabled = true): boolean {
  return useSyncExternalStore(enabled ? subscribeWordSeg : noSubscription, isWordSegReady)
}

/** Starts loading the segmenter when one of the languages is written without
 *  spaces between words (ja, zh, th, lo, km, my). */
export function useWordSegForLanguages(source: string | null | undefined, target: string | null | undefined): void {
  const needed = usesNoSpaceScript(source) || usesNoSpaceScript(target)
  useEffect(() => {
    if (needed) void loadWordSeg()
  }, [needed])
}

/** Starts loading the segmenter once one of the texts shows a letter of a
 *  script written without spaces. */
export function useWordSegForText(a: string | null | undefined, b?: string | null): void {
  useEffect(() => {
    requestWordSegFor(a)
    requestWordSegFor(b)
  }, [a, b])
}
