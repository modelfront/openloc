import { describe, expect, it } from 'vitest'
import { offersUpdateFromFile } from './file-update'

const base = { isCustomer: false, canDownload: true, inView: false, archived: false }

describe('offersUpdateFromFile', () => {
  it('offers it to whoever downloads the file', () => {
    expect(offersUpdateFromFile(base)).toBe(true)
  })
  it("offers it to no one who may not write the file: a customer, a member who doesn't download, a linguist on a file joined in a view", () => {
    expect(offersUpdateFromFile({ ...base, isCustomer: true })).toBe(false)
    expect(offersUpdateFromFile({ ...base, canDownload: false })).toBe(false)
    expect(offersUpdateFromFile({ ...base, inView: true })).toBe(false)
  })
  it('offers it on no file of an archived project', () => {
    expect(offersUpdateFromFile({ ...base, archived: true })).toBe(false)
  })
})
