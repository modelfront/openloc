import { request } from './request'
import type { JoinRow, Result as SegmentEditResult, SplitRequest } from '../types/segmentedit'

export type { JoinRow, SegmentEditResult, SplitRequest }

/** Split one row of the job at an offset in its source text. Only this job
 *  changes; the file's other languages keep their segments. */
export const splitSegment = (jobId: number, req: SplitRequest) =>
  request<{ data: SegmentEditResult }>(`/jobs/${jobId}/segments/split`, {
    method: 'POST',
    body: JSON.stringify(req),
  }).then(r => r.data)

/** Undo the join that made the row of this translation, while that join is
 *  the row's last change: the rows come back as they were. */
export const unjoinSegment = (jobId: number, translationId: number) =>
  request<{ data: SegmentEditResult }>(`/jobs/${jobId}/segments/unjoin`, {
    method: 'POST',
    body: JSON.stringify({ translation_id: translationId }),
  }).then(r => r.data)

/** Join rows that follow each other in the job, in document order. With
 *  `dryRun` the server only checks the join: it answers as the join would and
 *  changes nothing. */
export const joinSegments = (jobId: number, rows: JoinRow[], opts?: { dryRun?: boolean }) =>
  request<{ data: SegmentEditResult }>(`/jobs/${jobId}/segments/join`, {
    method: 'POST',
    body: JSON.stringify(opts?.dryRun ? { rows, dry_run: true } : { rows }),
  }).then(r => r.data)
