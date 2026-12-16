import { useState } from 'react'
import { Bug } from 'lucide-react'
import { isLoggedIn } from '@/api'
import { useCanReportIssues } from '@/hooks/useCanReportIssues'
import { Button } from '@/components/ui/button'
import { ReportIssueDialog } from './ReportIssueDialog'

/**
 * "Report this issue" on a crash screen, with the error as the title. Only for
 * a signed-in user outside the Playground, on a deployment with operators.
 */
export function ReportCrashButton({ error }: { error: Error }) {
  const [open, setOpen] = useState(false)
  const canReport = useCanReportIssues(isLoggedIn())
  if (!canReport) return null
  const title = `Crash: ${error.message}`.slice(0, 200)
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)} data-testid="report-crash">
        <Bug />
        Report this issue
      </Button>
      <ReportIssueDialog open={open} onClose={() => setOpen(false)} defaults={{ kind: 'bug', title }} />
    </>
  )
}
