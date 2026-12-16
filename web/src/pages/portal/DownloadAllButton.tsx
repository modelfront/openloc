import { useState } from 'react'
import { Download } from 'lucide-react'
import { toast } from 'sonner'
import { downloadPortalArchive } from '@/api'
import { portalErrorText } from '@/lib/portal'
import { Button } from '@/components/ui/button'

/**
 * Download all: every language of the requests, as one zip. It waits until
 * each one is finished, so the zip is complete, and stays off while one
 * failed.
 */
export function DownloadAllButton({ ids, status, variant = 'outline', label, testId = 'portal-download-all' }: {
  ids: number[]
  /** The requests' state, as `PortalRequest.status`. */
  status: string
  /** Set: an icon alone, named `label` (a list line); else the words. */
  label?: string
  /** `default` (filled) when it is the card's main action. */
  variant?: 'default' | 'outline'
  testId?: string
}) {
  const [busy, setBusy] = useState(false)
  const blocked = status === 'running' ? 'Wait until every translation is finished.'
    : status === 'failed' ? 'A translation failed.' : undefined
  const download = async () => {
    setBusy(true)
    try {
      await downloadPortalArchive(ids)
    } catch (err) {
      toast.error(portalErrorText(err, 'Could not download the translations'))
    } finally {
      setBusy(false)
    }
  }
  const shared = {
    loading: busy,
    disabled: blocked != null,
    disabledReason: blocked,
    onClick: download,
    'data-testid': testId,
  }
  if (label) {
    return <Button variant="ghost" size="icon-sm" tooltip={label} {...shared}><Download /></Button>
  }
  return (
    <Button variant={variant} size="sm" startIcon={<Download />} {...shared}>
      Download all
    </Button>
  )
}
