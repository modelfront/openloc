import { clsx, type ClassValue } from "clsx"
import { extendTailwindMerge } from "tailwind-merge"

// `--spacing-input` (index.css) is a custom scale value, so tailwind-merge has
// no way to know `h-input` belongs to the height group. Without registering it,
// `cn('h-input', 'h-7')` keeps BOTH and the caller's override silently loses to
// the cascade.
const twMerge = extendTailwindMerge({
  extend: { theme: { spacing: ["input"] } },
})

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

/** Upper-cases the first character only: "term base" → "Term base", "TM" stays "TM". */
export function capitalize(text: string) {
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** items cut into consecutive slices of at most size. */
export function chunk<T>(items: readonly T[], size: number): T[][] {
  const out: T[][] = []
  for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size))
  return out
}
