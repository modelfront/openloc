// What an assign picker writes under a name, from the server's verdict and
// ranking. The Tasks tab's Assign menu and the vendor organization's assign
// dialog share it.
import type { AssignRank, LimitVerdict } from '../api'

/** The reasons as one line: "no en→de language pair · Review is not among the allowed steps". */
export function verdictLine(v: LimitVerdict): string | undefined {
  return v.reasons.length > 0 ? v.reasons.map(r => r.text).join(' · ') : undefined
}

/** The line under a person: how they fit the tasks ("en→de match · 3 active
 *  jobs"), or why they may not take them. */
export function candidateLine(c: LimitVerdict & AssignRank): string | undefined {
  return c.qualified && c.match?.length ? c.match.join(' · ') : verdictLine(c)
}
