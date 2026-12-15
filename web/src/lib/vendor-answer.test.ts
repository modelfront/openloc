import { describe, it, expect } from 'vitest'

import type { VendorAnswerFields } from '@/api'
import { formatDayMonth } from './datetime-format'
import { leadingVendorAnswer, openVendorAnswer, vendorAnswerChip, vendorAnswerDetail } from './vendor-answer'

describe('vendor answer', () => {
  it('shows no chip for an accepted task or one never sent to a vendor', () => {
    expect(openVendorAnswer({ vendor_answer: 'accepted' })).toBeNull()
    expect(openVendorAnswer({})).toBeNull()
    expect(openVendorAnswer({ vendor_answer: '' })).toBeNull()
  })

  it('names the vendor to the client and speaks to the vendor itself', () => {
    expect(vendorAnswerChip('waiting', 'client', 'Acme')).toEqual({ label: 'Waiting for Acme', color: 'yellow' })
    expect(vendorAnswerChip('declined', 'client', 'Acme')).toEqual({ label: 'Declined by Acme', color: 'red' })
    expect(vendorAnswerChip('waiting', 'vendor').label).toBe('Waiting for your answer')
    expect(vendorAnswerChip('waiting', 'client', '').label).toBe('Waiting for the vendor')
  })

  it('names the proposed deadline on both sides', () => {
    const at = '2099-01-02T17:00:00Z'
    expect(vendorAnswerChip('proposed', 'client', 'Acme', at)).toEqual({ label: `Proposed due: ${formatDayMonth(at)}`, color: 'blue' })
    expect(vendorAnswerChip('proposed', 'vendor', null, at).label).toBe(`Proposed due: ${formatDayMonth(at)}`)
    expect(vendorAnswerChip('proposed', 'client', 'Acme').label).toBe('Proposed due')
  })

  it('leads with a decline, then a proposal, then a wait', () => {
    const tasks: (VendorAnswerFields & { id: number })[] = [
      { id: 1, vendor_answer: 'waiting' },
      { id: 2, vendor_answer: 'proposed' },
      { id: 3, vendor_answer: 'accepted' },
    ]
    expect(leadingVendorAnswer(tasks)).toEqual({ answer: 'proposed', task: tasks[1] })
    expect(leadingVendorAnswer([...tasks, { id: 4, vendor_answer: 'declined' }])?.task.id).toBe(4)
    expect(leadingVendorAnswer([tasks[2]])).toBeNull()
  })

  it("quotes a decline's reason", () => {
    expect(vendorAnswerDetail({ vendor_answer: 'declined', vendor_decline_reason: 'No reviewer' }, 'client')).toBe('Reason: No reviewer')
  })
})
