import { describe, expect, it } from 'vitest'
import { carrierLabel, packedLabelText } from '../packedLabel'

describe('packedLabelText', () => {
  it('names the carrier and the barcode', () => {
    expect(packedLabelText({ shipment_id: 's', carrier: 1, barcode: '3SABC', tracking_url: '' })).toBe('PostNL · 3SABC')
    expect(packedLabelText({ shipment_id: 's', carrier: 4, barcode: '', tracking_url: '' })).toBe('DPD')
  })

  it('shows the id of a carrier it does not know', () => {
    expect(carrierLabel(99)).toBe('#99')
  })
})
