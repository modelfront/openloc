import { Suspense } from 'react'

import { lazyWithReload } from '@/lib/lazy-reload'
import { ErrorBoundary } from '@/components/ErrorBoundary'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'

// The CAT editor is the heaviest page (TipTap + ProseMirror ~70KB gzipped), so
// it loads lazily. lazyWithReload recovers from stale-chunk failures during a
// rolling deploy: a browser holding the pre-deploy index.html requests an old
// chunk hash that no longer exists, and a one-time reload pulls the fresh
// bundle instead of showing "CAT editor crashed" (see lazy-reload.ts).
const CATEditor = lazyWithReload(() => import('@/pages/CATEditor'), 'CATEditor')
const MultiFileEditor = lazyWithReload(() => import('@/pages/MultiFileEditor'), 'MultiFileEditor')

/** The editor of one job (`file`) or of several files at once (`scope`), as a route element. */
export function EditorRoutePage({ kind }: { kind: 'file' | 'scope' }) {
  const Editor = kind === 'file' ? CATEditor : MultiFileEditor
  return (
    <ErrorBoundary title="CAT editor crashed">
      <Suspense fallback={<LoadingPlaceholder continues message="Loading editor…" />}>
        <Editor />
      </Suspense>
    </ErrorBoundary>
  )
}
