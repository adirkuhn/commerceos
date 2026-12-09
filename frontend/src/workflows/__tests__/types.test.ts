import { describe, expect, it } from 'vitest'
import { ownTexts, paymentText, unknownPlaceholders } from '../types'

const standard = { en: 'Please pay {amount}.', nl: 'Graag {amount} betalen.', 'pt-BR': 'Pague {amount}.' }

describe('workflow texts', () => {
  it('prints its own text, else the standard one', () => {
    expect(paymentText({ payment_texts: { nl: 'Betaal.' }, standard_payment_texts: standard }, 'nl')).toBe('Betaal.')
    expect(paymentText({ payment_texts: { nl: 'Betaal.' }, standard_payment_texts: standard }, 'en')).toBe('Please pay {amount}.')
  })

  it('saves only texts of its own: the standard one, or none, follows the standard', () => {
    expect(ownTexts({ en: ' Please pay {amount}. ', nl: 'Betaal {amount}.', 'pt-BR': '  ' }, standard)).toEqual({ nl: 'Betaal {amount}.' })
  })

  it('finds names in braces that are no value', () => {
    expect(unknownPlaceholders('{amount} {amont} {x} {amont} {Amount}')).toEqual(['amont', 'x'])
  })
})
