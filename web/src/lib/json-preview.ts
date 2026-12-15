/**
 * Pretty-prints a sample JSON value the way `JSON.stringify(v, null, 2)` does,
 * with one difference: every non-empty array ends in a `…` line. A preview
 * built from one example segment, one TM match and one term would otherwise
 * read as "exactly one is sent"; the ellipsis says the list holds more.
 *
 * The output is for reading only — the `…` makes it invalid JSON.
 */
export function previewJSON(value: unknown, indent = ''): string {
  const inner = indent + '  '
  if (Array.isArray(value)) {
    if (value.length === 0) return '[]'
    const items = value.map(v => inner + previewJSON(v, inner))
    return `[\n${items.join(',\n')},\n${inner}…\n${indent}]`
  }
  if (value !== null && typeof value === 'object') {
    const entries = Object.entries(value)
    if (entries.length === 0) return '{}'
    const lines = entries.map(([k, v]) => `${inner}${JSON.stringify(k)}: ${previewJSON(v, inner)}`)
    return `{\n${lines.join(',\n')}\n${indent}}`
  }
  return JSON.stringify(value) ?? 'null'
}
