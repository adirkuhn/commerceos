import { describe, expect, it } from 'vitest'
import type { MessageTemplate } from '../../types'
import { draftsOf, languageView, missingLanguages, ownLanguage, toSave, withLanguageDesign } from '../templateTexts'

function tpl(over: Partial<MessageTemplate> = {}): MessageTemplate {
  return {
    id: 't', name: 'T', category: 'purchase', channels: ['email'], subject: 'Olá', body: '<p>Olá</p>', text_body: '', enabled: true,
    text_language: 'pt-BR', translations: { en: { subject: 'Hi', body: '<p>Hi</p>', text_body: '', design: { gjs: 1 } } },
    design: { pt: true }, created_at: '', updated_at: '', ...over,
  }
}

describe('templateTexts', () => {
  it('own language is the template one, else the shop one', () => {
    expect(ownLanguage(tpl(), 'en')).toBe('pt-BR')
    expect(ownLanguage(tpl({ text_language: '' }), 'nl')).toBe('nl')
  })

  it('drafts per language, missing ones empty', () => {
    const d = draftsOf(tpl(), 'en')
    expect(d['pt-BR'].subject).toBe('Olá')
    expect(d.en.subject).toBe('Hi')
    expect(missingLanguages(d)).toEqual(['nl'])
  })

  it('saves own words as the template, others with words as translations', () => {
    const d = draftsOf(tpl(), 'en')
    expect(toSave(d, 'pt-BR')).toEqual({
      subject: 'Olá', body: '<p>Olá</p>', text_body: '', text_language: 'pt-BR',
      translations: { en: { subject: 'Hi', body: '<p>Hi</p>', text_body: '' } },
    })
  })

  it('a design saved in another language goes in its translation, own words unchanged', () => {
    const out = withLanguageDesign(tpl(), 'en', 'nl', { subject: 'Hoi', body: '<p>Hoi</p>', design: { nl: 1 } })
    expect(out).toEqual({
      subject: 'Olá', body: '<p>Olá</p>', text_body: '', text_language: 'pt-BR',
      translations: {
        en: { subject: 'Hi', body: '<p>Hi</p>', text_body: '' },
        nl: { subject: 'Hoi', body: '<p>Hoi</p>', text_body: '', design: { nl: 1 } },
      },
    })
  })

  it('a design saved in the own language is the template design', () => {
    expect(withLanguageDesign(tpl(), 'en', 'pt-BR', { subject: 'Oi', body: '<p>Oi</p>', design: { x: 1 } }))
      .toEqual({ subject: 'Oi', body: '<p>Oi</p>', design: { x: 1 }, text_body: '', text_language: 'pt-BR' })
  })

  it('the language view shows that language words and design', () => {
    const v = languageView(tpl(), 'en', 'en')
    expect(v.subject).toBe('Hi')
    expect(v.design).toEqual({ gjs: 1 })
    expect(languageView(tpl(), 'nl', 'en').body).toBe('')
  })
})
