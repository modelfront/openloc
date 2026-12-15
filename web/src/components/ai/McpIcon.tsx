import { siModelcontextprotocol } from 'simple-icons'
import { cn } from '@/lib/utils'

// The Model Context Protocol mark, drawn in the text colour like a lucide
// icon, so it sits in a menu or a heading beside them.
export function McpIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" className={cn('size-4 shrink-0', className)}>
      <path d={siModelcontextprotocol.path} />
    </svg>
  )
}
