import { describe, expect, it } from 'vitest'
import '../../i18n/i18n'
import { defaultMail, documentDate, documentMoney } from '../mailText'

describe('defaultMail', () => {
  it('writes the email in the document language, not the screen one', () => {
    const m = defaultMail('invoice', 'nl', { number: '2026-0001', shop: 'Example Shop', name: 'Jan Voorbeeld', total: '€ 30,25', due: '11-12-2026' })

    expect(m.subject).toBe('Factuur 2026-0001 van Example Shop')
    expect(m.message).toBe('Beste Jan Voorbeeld,\n\nIn de bijlage vind je factuur 2026-0001 van € 30,25. Graag ontvangen we de betaling voor 11-12-2026.\n\nMet vriendelijke groet,\nExample Shop')
  })

  it('a quote in Portuguese, without a name', () => {
    const m = defaultMail('quote', 'pt-BR', { number: 'Q-0007', shop: 'Example Shop', name: '', total: 'R$ 10,00' })

    expect(m.subject).toBe('Orçamento Q-0007 de Example Shop')
    expect(m.message.startsWith('Olá,')).toBe(true)
  })
})

describe('document formats', () => {
  it('writes money and dates as documents do', () => {
    expect(documentMoney(3025, 'EUR', 'nl')).toMatch(/€\s?30,25/)
    expect(documentMoney(3025, 'EUR', 'en')).toBe('€30.25')
    expect(documentDate('2026-12-11')).toBe('11-12-2026')
  })
})
