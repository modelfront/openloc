// Shared render harness for EditorToolbar tests. Each test file still declares
// its own `vi.mock` calls (they are hoisted per file); this owns the props the
// editor would pass and the element the Find and replace strip portals into.

import { useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { UserEvent } from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { EditorToolbar, type FocusRequest } from '../components/editor-toolbar/EditorToolbar'
import { DEFAULT_FILTERS, type SegmentFilters } from '../lib/segment-filters'
import type { EditorSearchState } from '../hooks/useEditorRows'

/** A find-replace response that skipped nothing. */
export const NONE_SKIPPED = { locked: 0, held: 0, skipped_tags: 0, conflicts: 0, rejected: 0, failed: 0 }

export const find = {
  jobs: { jobIds: [42], jobOf: () => 42 },
  onHighlight: vi.fn(),
  onScrollToTranslation: vi.fn(),
  onDeactivate: vi.fn(),
  onComplete: vi.fn(),
}

export interface HarnessProps {
  initial?: Partial<SegmentFilters>
  findProps?: Partial<ComponentProps<typeof EditorToolbar>['find']>
  searchState?: EditorSearchState
  focusRequest?: FocusRequest | null
  statusCounts?: Record<string, number>
  commentCountsUnavailable?: boolean
  qaReportUnavailable?: boolean
  actions?: ReactNode
  totalCount?: number
  filteredCount?: number
  sourceLanguage?: string
  targetLanguage?: string
}

let target: HTMLDivElement | null = null

/** The element the strip portals into, as the grid card's top is in the editor. */
export const stripTarget = () => target as HTMLDivElement
/** A fresh strip target for each test: call in `beforeEach`. */
export function attachStripTarget() {
  target = document.createElement('div')
  document.body.appendChild(target)
}
/** Call in `afterEach`. */
export function detachStripTarget() {
  target?.remove()
  target = null
}

// The editor owns the filters; the harness keeps them in state the same way,
// so a committed search or a toggled pill is what the next render reads.
function Harness({ initial, findProps, onChange, ...rest }: HarnessProps & { onChange: (f: SegmentFilters) => void }) {
  const [filters, setFilters] = useState<SegmentFilters>({ ...DEFAULT_FILTERS, ...initial })
  const findInputRef = useRef<HTMLInputElement>(null)
  const replaceInputRef = useRef<HTMLInputElement>(null)
  return (
    <EditorToolbar
      editorId={42}
      filters={filters}
      onChange={patch => { const next = { ...filters, ...patch }; onChange(next); setFilters(next) }}
      searchState={null}
      totalCount={10}
      filteredCount={10}
      find={{ ...find, ...findProps }}
      findInputRef={findInputRef}
      replaceInputRef={replaceInputRef}
      focusRequest={null}
      stripTarget={target}
      sourceLanguage="en-US"
      targetLanguage="de-DE"
      {...rest}
    />
  )
}

export function renderToolbar(props: HarnessProps = {}, wrap: (ui: ReactNode) => ReactNode = ui => ui) {
  const onChange = vi.fn()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (p: HarnessProps) => wrap(
    <QueryClientProvider client={client}><Harness onChange={onChange} {...p} /></QueryClientProvider>,
  )
  const result = render(ui(props))
  return { onChange, rerender: (p: HarnessProps) => result.rerender(ui(p)) }
}

export const findField = () => screen.getByTestId('segment-search')
export const replaceField = () => screen.getByPlaceholderText('Replace...')
export const btn = (name: string) => screen.getByRole('button', { name })
export const openStrip = (user: UserEvent) => user.click(screen.getByTestId('find-strip-toggle'))

/** Opens Find and replace, types the text and commits it with Enter. */
export async function search(user: UserEvent, text: string) {
  await openStrip(user)
  await user.type(findField(), text)
  await user.keyboard('{Enter}')
}
