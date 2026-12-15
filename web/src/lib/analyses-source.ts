// Where an Analyses tab reads and writes its saved analyses: the client's
// project API (every analysis of the project, its vendors' too), or a vendor's
// view of the client's project (the finished analyses of the client and of
// other vendors cut to the vendor's jobs, plus the vendor's own).

import type { QueryKey } from '@tanstack/react-query'

import {
  createAnalysis, deleteAnalysis, exportAnalysis, getAnalysis, listAnalyses,
  type AnalysisExportFormat, type AnalysisListItem, type CreateAnalysisInput, type JobAnalysis,
} from '@/api/analyses'
import { listJobs } from '@/api/analytics'
import {
  createVendorAnalysis, deleteVendorAnalysis, exportVendorAnalysis, getVendorAnalysis, listVendorAnalyses,
  type VendorAnalysis,
} from '@/api/vendor-work'
import { queryKeys } from '@/lib/query-keys'
import type { AnalysisBandsSetup } from '@/lib/analysis-bands'

/** What an Analyses tab shows of one saved analysis; vendor_name names the
 *  vendor org that ran it. */
export type AnalysisRow = Pick<AnalysisListItem, 'id' | 'name' | 'status' | 'error_message' | 'job_ids' | 'created_at' | 'completed_at' | 'source_language' | 'vendor_name'>
  & { analysis_bands?: AnalysisBandsSetup | null }

/** A job New analysis can include. */
export type AnalysisJob = { id: number; file_name: string; target_language: string }

export interface AnalysesSource<A extends AnalysisRow = AnalysisRow> {
  listKey: QueryKey
  list: () => Promise<A[]>
  detailKey: (id: number) => QueryKey
  get: (id: number) => Promise<{ analysis: A; breakdowns: JobAnalysis[] }>
  /** Absent on a read-only tab: no New analysis. */
  create?: (input: CreateAnalysisInput) => Promise<unknown>
  remove: (id: number) => Promise<unknown>
  /** Whether the row offers Delete. */
  canDelete: (a: A) => boolean
  exportFile: (id: number, format: AnalysisExportFormat) => Promise<void>
  jobsKey: QueryKey
  listJobs: () => Promise<AnalysisJob[]>
}

/** A source New analysis can write to. */
export type WritableAnalysesSource<A extends AnalysisRow = AnalysisRow> = AnalysesSource<A> & Required<Pick<AnalysesSource<A>, 'create'>>

export function clientAnalysesSource(projectId: number): WritableAnalysesSource<AnalysisListItem> {
  return {
    listKey: queryKeys.analyses.list(projectId),
    list: () => listAnalyses(projectId),
    detailKey: id => queryKeys.analyses.detail(id),
    get: id => getAnalysis(id),
    create: input => createAnalysis(projectId, input),
    remove: id => deleteAnalysis(id),
    canDelete: () => true,
    exportFile: (id, format) => exportAnalysis(id, format),
    jobsKey: ['project-jobs-list', projectId],
    listJobs: () => listJobs(projectId),
  }
}

/** A vendor's analyses of a client project. `jobs` are the vendor's jobs
 *  there, which its own analyses may cover. */
export function vendorAnalysesSource(projectId: number, jobs: AnalysisJob[]): WritableAnalysesSource<VendorAnalysis> {
  return {
    listKey: queryKeys.vendorWork.analyses(projectId),
    list: () => listVendorAnalyses(projectId),
    detailKey: id => queryKeys.vendorWork.analysis(id),
    get: id => getVendorAnalysis(id),
    create: input => createVendorAnalysis(projectId, input),
    remove: id => deleteVendorAnalysis(id),
    canDelete: a => a.own,
    exportFile: (id, format) => exportVendorAnalysis(id, format),
    jobsKey: [...queryKeys.vendorWork.project(projectId), 'jobs'],
    listJobs: async () => jobs,
  }
}

/** A portal customer's own request, read-only: they list, open and export
 *  its analyses, and neither run nor delete one. */
export function readOnlyAnalysesSource(projectId: number): AnalysesSource<AnalysisListItem> {
  return { ...clientAnalysesSource(projectId), create: undefined, canDelete: () => false }
}
