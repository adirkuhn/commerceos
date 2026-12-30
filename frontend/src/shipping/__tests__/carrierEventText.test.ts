import { describe, it, expect } from 'vitest'
import i18next from 'i18next'
import { carrierEventText, CARRIER_EVENT_CODES } from '../carrierEventText'

const t = (lng: string) => i18next.getFixedT(lng, 'shipping')

describe('carrierEventText', () => {
  it('names every known carrier event in every language', () => {
    for (const lng of ['en', 'pt-BR', 'nl']) {
      for (const [carrier, { codes }] of Object.entries(CARRIER_EVENT_CODES)) {
        for (const code of codes) {
          const text = carrierEventText(t(lng), Number(carrier), code, 'carrier words')
          expect(text, `${carrier} ${code} ${lng}`).not.toBe('carrier words')
          expect(text, `${carrier} ${code} ${lng}`).not.toMatch(/carrierEvent/)
          expect(text, `${carrier} ${code} ${lng}`).not.toBe('')
        }
      }
    }
    expect(carrierEventText(t('en'), 4, '03', 'Onderweg voor uitlevering')).toBe('Out for delivery')
    expect(carrierEventText(t('en'), 4, '05', 'Onderweg')).toBe('On its way')
  })

  it('shows the carrier’s own words for an unknown code or carrier', () => {
    expect(carrierEventText(t('en'), 1, 'Z99', 'Iets nieuws')).toBe('Iets nieuws')
    expect(carrierEventText(t('en'), 9, '03', 'DHL words')).toBe('DHL words')
    expect(carrierEventText(t('en'), 9, 'X1', '')).toBe('X1')
  })
})
