// jsdom has no Web Worker. This stand-in answers a name regex request on the
// next tick with the same code and messages as the real worker
// (lib/name-regex.worker.ts), so pages that filter by regex work in tests as
// in the browser, only on the main thread.

import { regexNameMatchesInChunks } from '../lib/name-filter'
import type { NameRegexRequest, NameRegexResponse, NameRegexWorker } from '../lib/name-regex-worker'

export class InlineNameRegexWorker implements NameRegexWorker {
  onmessage: ((e: MessageEvent<NameRegexResponse>) => void) | null = null
  onerror: ((e: Event) => void) | null = null
  terminated = false
  requests: NameRegexRequest[] = []

  postMessage(req: NameRegexRequest) {
    this.requests.push(req)
    this.later(() => {
      const matches = regexNameMatchesInChunks(req.pattern, req.names, () => this.send({ id: req.id, done: false }))
      this.send({ id: req.id, done: true, matches })
    })
  }

  terminate() {
    this.terminated = true
  }

  /** Delivers a message as the real worker would, unless terminated. */
  send(res: NameRegexResponse) {
    if (!this.terminated) this.onmessage?.({ data: res } as MessageEvent<NameRegexResponse>)
  }

  protected later(fn: () => void) {
    setTimeout(fn, 0)
  }
}

/** A worker that starts the request, then never answers, like one stuck on a slow pattern. */
export class StuckNameRegexWorker extends InlineNameRegexWorker {
  override postMessage(req: NameRegexRequest) {
    this.requests.push(req)
    this.later(() => this.send({ id: req.id, done: false }))
  }
}

/** A worker that never starts: its script is still loading, or failed to. */
export class SilentNameRegexWorker extends InlineNameRegexWorker {
  override postMessage(req: NameRegexRequest) {
    this.requests.push(req)
  }
}
