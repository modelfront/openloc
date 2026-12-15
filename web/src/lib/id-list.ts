/** The ids in a URL value like `?request=1,2`: positive integers, each once, in order. */
export function parseIdList(raw: string | null): number[] {
  const out: number[] = []
  for (const part of (raw ?? '').split(',')) {
    const id = Number(part)
    if (Number.isInteger(id) && id > 0 && !out.includes(id)) out.push(id)
  }
  return out
}
