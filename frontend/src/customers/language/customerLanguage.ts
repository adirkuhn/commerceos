import type { Customer, DocumentLanguage } from '../types'

// A customer's one language (backend: document_language): their invoices,
// quotes and messages are written in it. '' is none set -- documents use
// the shop's language, messages the order's, else the shop's.

export type LanguageKey = 'shopLanguage' | 'english' | 'dutch' | 'portuguese'

// Every choice, '' (none set) first; key names its label under
// customers:edit.invoicing.languages.
export const LANGUAGE_OPTIONS: readonly { value: DocumentLanguage; key: LanguageKey }[] = [
  { value: '', key: 'shopLanguage' },
  { value: 'en', key: 'english' },
  { value: 'nl', key: 'dutch' },
  { value: 'pt-BR', key: 'portuguese' },
]

// The languages a customer can be given (none set left out).
export const SET_LANGUAGES = LANGUAGE_OPTIONS.filter(o => o.value !== '')

export function customerLanguage(c: Pick<Customer, 'invoicing'>): DocumentLanguage {
  return c.invoicing?.language ?? ''
}

export function hasNoLanguage(c: Pick<Customer, 'invoicing'>): boolean {
  return customerLanguage(c) === ''
}

export function languageKey(l: DocumentLanguage): LanguageKey {
  return LANGUAGE_OPTIONS.find(o => o.value === l)?.key ?? 'shopLanguage'
}
