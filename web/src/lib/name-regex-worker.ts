// The worker that runs the name regex search off the page's thread, so a slow
// pattern can be stopped (hooks/use-name-match.ts). Tests swap the factory
// for an inline stand-in (src/test/setup.ts): jsdom has no Worker.

export interface NameRegexRequest {
  id: number
  pattern: string
  names: readonly string[]
}

/**
 * A progress report, sent before each chunk of names (the time limit restarts
 * on each, so a long list is never cut off), or the answer.
 */
export type NameRegexResponse =
  | { id: number; done: false }
  /** `matches`: one entry per requested name, in order. */
  | { id: number; done: true; matches: boolean[] }

export interface NameRegexWorker {
  onmessage: ((e: MessageEvent<NameRegexResponse>) => void) | null
  /** Fires when the worker's script fails to load or throws. */
  onerror: ((e: ErrorEvent) => void) | null
  postMessage(req: NameRegexRequest): void
  terminate(): void
}

export function createNameRegexWorker(): NameRegexWorker {
  return new Worker(new URL('./name-regex.worker.ts', import.meta.url), { type: 'module' })
}
