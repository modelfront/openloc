// A count in an analysis table: the number, and under it the part that was
// auto-approved, when there is any. The Analyses tab and its Expand view
// show every count this way.

import type { AnalysisCount } from '../api/analyses'

export function AnalysisCountText({ count }: { count: AnalysisCount }) {
  return (
    <>
      {count.total.toLocaleString()}
      {count.autoApproved > 0 && (
        <div className="text-[10px] font-normal text-gray-500">
          {count.autoApproved.toLocaleString()} auto-approved
        </div>
      )}
    </>
  )
}
