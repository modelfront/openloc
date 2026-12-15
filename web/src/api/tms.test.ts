import { describe, it, expect, vi, beforeEach } from 'vitest'

const mockRequest = vi.fn()
vi.mock('./request', () => ({
  request: (...a: unknown[]) => mockRequest(...a),
  getToken: () => null,
  BASE: '/api',
}))

const mockDownloadFrom = vi.fn()
vi.mock('./download', () => ({
  downloadFrom: (...a: unknown[]) => mockDownloadFrom(...a),
}))

import { exportTMX, listTMEntries, listTMEditors } from './tms'

const BASE = { searchSource: true, searchTarget: true, caseSensitive: false, useRegex: false, exactMatch: false }
const query = () => new URLSearchParams(String(mockRequest.mock.calls[0][0]).split('?')[1])

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
})

describe('listTMEntries search options', () => {
  it('sends nothing extra for the defaults', async () => {
    await listTMEntries(1, { search: 'hello', searchOptions: BASE })
    expect(Object.fromEntries(query())).toEqual({ q: 'hello' })
  })

  it('sends one scope when only one field is searched', async () => {
    await listTMEntries(1, { search: 'hello', searchOptions: { ...BASE, searchSource: false } })
    expect(query().get('scope')).toBe('target')
  })

  it('sends the match flags', async () => {
    await listTMEntries(1, { search: 'a.b', searchOptions: { ...BASE, searchTarget: false, exactMatch: true, caseSensitive: true, useRegex: true } })
    expect(Object.fromEntries(query())).toEqual({
      q: 'a.b', scope: 'source', exact: 'true', case_sensitive: 'true', regex: 'true',
    })
  })

  it('ignores the options when there is no search text', async () => {
    await listTMEntries(1, { searchOptions: { ...BASE, useRegex: true } })
    expect(mockRequest.mock.calls[0][0]).toBe('/tms/1/entries')
  })
})

describe('exportTMX scope', () => {
  beforeEach(() => mockDownloadFrom.mockReset().mockResolvedValue(undefined))

  it.each([
    ['confirmed', '/tms/7/export', 'Marketing.tmx'],
    ['pending', '/tms/7/export?status=pending', 'Marketing (pending).tmx'],
    ['all', '/tms/7/export?status=all', 'Marketing (all).tmx'],
  ] as const)('%s downloads from %s', async (scope, path, name) => {
    await exportTMX(7, 'Marketing', scope)
    expect(mockDownloadFrom).toHaveBeenCalledWith(path, name)
  })

  it('exports the confirmed entries by default', async () => {
    await exportTMX(7, 'Marketing')
    expect(mockDownloadFrom).toHaveBeenCalledWith('/tms/7/export', 'Marketing.tmx')
  })
})

describe('listTMEntries editor filter', () => {
  it('sends the last editor as updated_by', async () => {
    await listTMEntries(1, { updatedBy: 'Ana <ana@test.com>' })
    expect(query().get('updated_by')).toBe('Ana <ana@test.com>')
  })

  it('sends no updated_by when no editor is picked', async () => {
    await listTMEntries(1, {})
    expect(mockRequest.mock.calls[0][0]).toBe('/tms/1/entries')
  })
})

describe('listTMEditors', () => {
  it('reads the TM editors list', async () => {
    mockRequest.mockResolvedValue({ data: ['Ana <ana@test.com>'] })
    await expect(listTMEditors(1)).resolves.toEqual(['Ana <ana@test.com>'])
    expect(mockRequest.mock.calls[0][0]).toBe('/tms/1/editors')
  })
})
