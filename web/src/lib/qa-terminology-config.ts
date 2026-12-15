import { parseQARuleConfig } from './qa-rule-config'

/** The terminology QA rule's config, every field spelled out. */
export interface TerminologyConfig {
  /** "Match term domain": when one source term has concepts in several
   *  domains and one matches the project's Domain label, only that one is
   *  checked. Off by default. */
  match_domain: boolean
}

/** The terminology rule's stored config, in any shape the API sends it. */
export function parseTerminologyConfig(raw: unknown): TerminologyConfig {
  return { match_domain: parseQARuleConfig(raw).match_domain === true }
}
