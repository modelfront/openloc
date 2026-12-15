import { request } from './request'
import { inspectUpload } from './inspect'
import type { FileRecord } from './projects'
import type { XMLLimit } from './filter-profiles'

/**
 * An attribute or a tag of a generic XML file whose values are whole
 * numbers: it could hold the most characters a translation may have. Mirrors
 * `internal/parser/xml_limit_scan.go`.
 */
export interface XMLLimitCandidate extends XMLLimit {
  /** How many values are a limit: a whole number above 0. */
  count: number
  /** The first few different limit values. */
  samples: string[]
  /** The name suggests a limit (max, limit, len, size). */
  likely: boolean
}

export interface XMLLimitInspection {
  /** Likely limits first. */
  candidates: XMLLimitCandidate[]
  /** The first candidate, when its name suggests a limit: the upload asks. */
  suggested?: XMLLimit
  /** The limit the file's filter profile names, when the file has it: the upload does not ask. */
  configured?: XMLLimit
}

/** Reads an .xml without storing it. */
export const inspectXMLLimit = (projectId: number, file: File, filterProfileId?: number) =>
  inspectUpload<{ xml_limit: XMLLimitInspection }>(projectId, file, filterProfileId).then(r => r.xml_limit)

export interface StoredXMLLimit {
  /** What the file is read with; an empty kind and name is no limit. */
  limit: XMLLimit
  candidates: XMLLimitCandidate[]
}

export const getXMLLimit = (projectId: number, fileId: number) =>
  request<{ data: StoredXMLLimit }>(`/projects/${projectId}/files/${fileId}/xml-limit`).then(r => r.data)

/** Only while the project is a draft: the file is segmented again. */
export const setXMLLimit = (projectId: number, fileId: number, limit: XMLLimit) =>
  request<{ data: FileRecord }>(`/projects/${projectId}/files/${fileId}/xml-limit`, {
    method: 'PUT',
    body: JSON.stringify(limit),
  }).then(r => r.data)
