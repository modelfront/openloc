import type { HTMLAttributes, ReactNode } from 'react'
import { cn } from '@/lib/utils'

/**
 * A read-only block of code or request text: monospace, framed, and capped in
 * height with its own scroll, so a long example never pushes what follows off
 * the screen. `wrap` folds long lines (prose, prompts); without it JSON keeps
 * its indentation and scrolls sideways.
 */
export function CodeBlock({ children, wrap = false, className, ...props }: {
  children: ReactNode
  wrap?: boolean
} & HTMLAttributes<HTMLPreElement>) {
  return (
    <pre
      {...props}
      className={cn(
        'max-h-72 overflow-auto rounded-md border border-border bg-muted/30 p-3 font-mono text-xs leading-relaxed text-muted-foreground/90',
        wrap && 'whitespace-pre-wrap break-words',
        className,
      )}
    >
      {children}
    </pre>
  )
}
