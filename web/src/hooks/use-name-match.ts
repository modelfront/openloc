import { useEffect, useMemo, useRef, useState } from 'react'
import { NAME_REGEX_TOO_SLOW, NAME_REGEX_UNAVAILABLE, matchesName, nameRegexError, type NameRegexError } from '../lib/name-filter'
import { createNameRegexWorker, type NameRegexResponse, type NameRegexWorker } from '../lib/name-regex-worker'

/**
 * How long the worker may go without a word once it has started a request: it
 * reports before each chunk of names (NAME_REGEX_CHUNK in lib/name-filter.ts), so this bounds the
 * time on one chunk, not on the whole list.
 */
export const NAME_REGEX_TIME_LIMIT_MS = 1000

/** How long a new worker may take to load its script and start the request. */
export const NAME_REGEX_START_LIMIT_MS = 10_000

export interface NameMatch {
  /** Whether a name passes the search; undefined until the first regex answer. */
  match: ((name: string) => boolean) | undefined
  /** Why the regex search shows nothing, or null. */
  error: NameRegexError | null
}

type Answer = { query: string; names: readonly string[] } & (
  | { matched: ReadonlySet<string>; error?: never }
  | { matched?: never; error: NameRegexError }
)

let nextRequestId = 0

/**
 * The name search of a list filtered in the browser. Plain text matches right
 * here. A regex runs in a worker, because a pattern from a shared link can
 * backtrack for minutes and would freeze the tab: past the time limit the
 * worker is stopped and the search shows nothing, with "Pattern too slow".
 */
export function useNameMatch(rows: readonly { name: string }[] | undefined, query: string, regex: boolean): NameMatch {
  const names = useMemo(() => rows?.map(r => r.name), [rows])
  const compileError = useMemo(() => nameRegexError(query, regex), [query, regex])
  const inWorker = regex && query !== '' && compileError == null
  const [answer, setAnswer] = useState<Answer | null>(null)
  const workerRef = useRef<NameRegexWorker | null>(null)

  useEffect(() => {
    if (!inWorker || !names) return
    const worker = (workerRef.current ??= createNameRegexWorker())
    const id = ++nextRequestId
    let answered = false
    const stop = () => {
      worker.terminate()
      if (workerRef.current === worker) workerRef.current = null
    }
    const fail = (error: NameRegexError) => {
      clearTimeout(timer)
      answered = true
      stop()
      setAnswer({ query, names, error })
    }
    // Loading the script is not the pattern's time: the limit starts with the
    // worker's first report on this request.
    let timer = setTimeout(() => fail(NAME_REGEX_UNAVAILABLE), NAME_REGEX_START_LIMIT_MS)
    worker.onerror = () => fail(NAME_REGEX_UNAVAILABLE)
    worker.onmessage = (e: MessageEvent<NameRegexResponse>) => {
      const res = e.data
      if (res.id !== id) return
      clearTimeout(timer)
      if (!res.done) {
        timer = setTimeout(() => fail(NAME_REGEX_TOO_SLOW), NAME_REGEX_TIME_LIMIT_MS)
        return
      }
      answered = true
      setAnswer({ query, names, matched: new Set(names.filter((_, i) => res.matches[i])) })
    }
    worker.postMessage({ id, pattern: query, names })
    return () => {
      clearTimeout(timer)
      // The next request would queue behind a pattern still running, so the
      // busy worker goes and the next request gets a fresh one.
      if (!answered) stop()
    }
  }, [inWorker, query, names])

  useEffect(() => () => {
    workerRef.current?.terminate()
    workerRef.current = null
  }, [])

  return useMemo((): NameMatch => {
    if (!regex || query === '') return { match: name => matchesName(name, query), error: null }
    if (compileError) return { match: () => false, error: compileError }
    if (!answer) return { match: undefined, error: null }
    // While the next answer is on its way, the last one stays on screen.
    const current = answer.query === query && answer.names === names
    const matched = answer.matched
    if (!matched) return { match: () => false, error: current ? answer.error : null }
    return { match: name => matched.has(name), error: null }
  }, [regex, query, compileError, answer, names])
}
