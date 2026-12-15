import { useEffect, useMemo } from 'react'
import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getJob } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { usePageTitle } from '@/hooks/usePageTitle'
import { TooltipProvider } from '@/components/ui/tooltip'
import { DocumentPreviewPane } from '@/components/preview/DocumentPreviewPane'
import { usePreviewReceiver } from '@/components/preview/preview-channel'
import { rememberPreviewWindowSize } from '@/components/preview/preview-window'
import { TestOrgBanner } from '@/components/layout/TestOrgBanner'

/**
 * The document preview popped out of the CAT editor into its own window
 * (preview-window). It follows the editor tab of the same job over
 * preview-channel: the open segment, the draft and saved text arrive there,
 * and a click here opens the segment in the editor. The same access as the
 * editor: the preview route answers only a member who may open the job.
 */
export default function DocumentPreviewPage() {
  const { jobId } = useParams<{ jobId: string }>()
  const jid = Number(jobId)
  const { data: job } = useQuery({ queryKey: queryKeys.job.detail(jid), queryFn: () => getJob(jid) })
  usePageTitle('Preview', job?.file_name)
  const { state, select } = usePreviewReceiver(jid)
  const saved = useMemo(() => new Map(state?.saved ?? []), [state?.saved])
  // The window opens at the size the user last gave it. The page fills the
  // window (the on-top window frames it edge to edge), so its size is the
  // window's.
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const onResize = () => {
      clearTimeout(timer)
      timer = setTimeout(() => rememberPreviewWindowSize({ width: window.innerWidth, height: window.innerHeight }), 300)
    }
    window.addEventListener('resize', onResize)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('resize', onResize)
    }
  }, [])
  return (
    <TooltipProvider delay={200}>
      <div className="h-screen flex flex-col bg-background">
        <TestOrgBanner />
        <div className="flex-1 min-h-0 p-2">
          <DocumentPreviewPane
            jobId={jid}
            format={job?.file_format}
            activeSegmentId={state?.activeSegmentId ?? null}
            draftText={state?.draftText ?? ''}
            sourceText={state?.sourceText ?? ''}
            saved={saved}
            onSelectSegment={select}
            note={state ? job?.file_name : 'Open this task in the editor to follow your segments here.'}
          />
        </div>
      </div>
    </TooltipProvider>
  )
}
