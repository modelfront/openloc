import { describe, expect, it } from 'vitest'

import { sortUpload } from './flare-package'

const file = (name: string) => new File(['x'], name)

describe('sortUpload', () => {
  it('leaves files without a zip to the file upload', () => {
    const files = [file('a.docx'), file('b.htm')]
    expect(sortUpload(files)).toEqual({ kind: 'files', files })
  })

  it('takes one zip, in any case, as a MadCap Flare project', () => {
    for (const name of ['Printer.zip', 'Printer.flprjzip', 'PRINTER.ZIP']) {
      const zip = file(name)
      expect(sortUpload([zip])).toEqual({ kind: 'flare', zip })
    }
  })

  it('refuses a zip with other files, and two zips', () => {
    expect(sortUpload([file('Printer.zip'), file('a.docx')]).kind).toBe('refused')
    expect(sortUpload([file('A.zip'), file('B.flprjzip')]).kind).toBe('refused')
  })

  it('does not take a name that only contains zip', () => {
    const files = [file('zip-codes.xlsx')]
    expect(sortUpload(files)).toEqual({ kind: 'files', files })
  })
})
