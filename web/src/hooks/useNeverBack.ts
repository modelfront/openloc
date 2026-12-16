import { useState } from 'react'

/**
 * The highest value seen while `running`: a rerun or added work can lower a
 * server's percent, and a bar that moves back reads as lost work. Not
 * running, it follows the value, and a new run starts from its own value.
 */
export function useNeverBack(value: number, running: boolean): number {
  const [seen, setSeen] = useState({ high: value, running })
  const high = running && seen.running ? Math.max(seen.high, value) : value
  if (high !== seen.high || running !== seen.running) setSeen({ high, running })
  return high
}
