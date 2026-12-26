import { describe, expect, it } from 'vitest'
import { customerLanguage, hasNoLanguage, languageKey, SET_LANGUAGES } from '../customerLanguage'

const invoicing = { attention: '', reminder_email: '', iban: '', payment_term_days: null }

describe('customerLanguage', () => {
  it('reads the one language, none set when the customer has no invoicing', () => {
    expect(customerLanguage({ invoicing: { ...invoicing, language: 'nl' } })).toBe('nl')
    expect(customerLanguage({})).toBe('')
    expect(hasNoLanguage({})).toBe(true)
    expect(hasNoLanguage({ invoicing: { ...invoicing, language: '' } })).toBe(true)
    expect(hasNoLanguage({ invoicing: { ...invoicing, language: 'pt-BR' } })).toBe(false)
  })

  it('names each language, and offers only real ones to set', () => {
    expect(languageKey('pt-BR')).toBe('portuguese')
    expect(languageKey('')).toBe('shopLanguage')
    expect(SET_LANGUAGES.map(l => l.value)).toEqual(['en', 'nl', 'pt-BR'])
  })
})
