import { regexNameMatchesInChunks } from './name-filter'
import type { NameRegexRequest, NameRegexResponse } from './name-regex-worker'

const post = (res: NameRegexResponse) => self.postMessage(res)

self.addEventListener('message', (e: MessageEvent<NameRegexRequest>) => {
  const { id, pattern, names } = e.data
  const matches = regexNameMatchesInChunks(pattern, names, () => post({ id, done: false }))
  post({ id, done: true, matches })
})
