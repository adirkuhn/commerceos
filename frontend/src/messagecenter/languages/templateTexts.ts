import type { MessageChannel, MessageTemplate, TemplateLanguage, TemplateText, TemplateTextInput } from '../types'

// A template has one name, rule, channels and switch, and its words per
// language (#297 part 4). A language without words is missing: a customer
// who reads it gets the whole message in the shop's language.

export const TEMPLATE_LANGUAGES: readonly TemplateLanguage[] = ['en', 'nl', 'pt-BR']

// i18n key (messages:languages.*) of each language's name.
export const LANGUAGE_NAME_KEYS = { en: 'english', nl: 'dutch', 'pt-BR': 'portuguese' } as const satisfies Record<TemplateLanguage, string>

export function isTemplateLanguage(v: string | undefined | null): v is TemplateLanguage {
  return !!v && (TEMPLATE_LANGUAGES as readonly string[]).includes(v)
}

// One language's words as the form edits them.
export interface TextDraft {
  subject: string
  body: string
  textBody: string
}

export type TextDrafts = Record<TemplateLanguage, TextDraft>

export const EMPTY_DRAFT: TextDraft = { subject: '', body: '', textBody: '' }

export function emptyDrafts(): TextDrafts {
  return { en: { ...EMPTY_DRAFT }, nl: { ...EMPTY_DRAFT }, 'pt-BR': { ...EMPTY_DRAFT } }
}

export function draftOf(t: Pick<TemplateText, 'subject' | 'body' | 'text_body'> | undefined): TextDraft {
  return t ? { subject: t.subject, body: t.body, textBody: t.text_body ?? '' } : { ...EMPTY_DRAFT }
}

export function isMissing(d: TextDraft): boolean {
  return !d.subject.trim() && !d.body.trim() && !d.textBody.trim()
}

// ownLanguage is the language of the template's own words: its
// text_language, or -- saved before languages -- the shop's.
export function ownLanguage(tpl: Pick<MessageTemplate, 'text_language'>, shop: TemplateLanguage): TemplateLanguage {
  return isTemplateLanguage(tpl.text_language) ? tpl.text_language : shop
}

// textIn is the template's words in lang (undefined when missing).
export function textIn(tpl: MessageTemplate, lang: TemplateLanguage, shop: TemplateLanguage): TemplateText | undefined {
  if (lang === ownLanguage(tpl, shop)) {
    return { subject: tpl.subject, body: tpl.body, text_body: tpl.text_body ?? '', design: tpl.design ?? null }
  }
  const text = tpl.translations?.[lang]
  return text && !isMissing(draftOf(text)) ? text : undefined
}

export function draftsOf(tpl: MessageTemplate, shop: TemplateLanguage): TextDrafts {
  const out = emptyDrafts()
  for (const l of TEMPLATE_LANGUAGES) out[l] = draftOf(textIn(tpl, l, shop))
  return out
}

export function missingLanguages(drafts: TextDrafts): TemplateLanguage[] {
  return TEMPLATE_LANGUAGES.filter(l => isMissing(drafts[l]))
}

export interface SavedTexts {
  subject: string
  body: string
  text_body: string
  text_language: TemplateLanguage
  translations: Partial<Record<TemplateLanguage, TemplateTextInput>>
}

// toSave is what the form saves: the own language's words as the
// template's, the others with words as its translations (missing ones
// left out). Designs are not sent: the stored one stays while its body is
// unchanged.
export function toSave(drafts: TextDrafts, own: TemplateLanguage): SavedTexts {
  const translations: SavedTexts['translations'] = {}
  for (const l of TEMPLATE_LANGUAGES) {
    if (l !== own && !isMissing(drafts[l])) {
      translations[l] = { subject: drafts[l].subject, body: drafts[l].body, text_body: drafts[l].textBody }
    }
  }
  const mine = drafts[own]
  return { subject: mine.subject, body: mine.body, text_body: mine.textBody, text_language: own, translations }
}

// withLanguageDesign is a template's update when the visual editor saved
// lang's email: its own words when lang is its language, else lang's
// translation (with its design), the other languages as they are.
export function withLanguageDesign(
  tpl: MessageTemplate, shop: TemplateLanguage, lang: TemplateLanguage,
  changes: { subject: string; body: string; design: Record<string, unknown> },
): Pick<SavedTexts, 'subject' | 'body' | 'text_body'> & { design?: Record<string, unknown>; text_language: TemplateLanguage; translations?: SavedTexts['translations'] } {
  const own = ownLanguage(tpl, shop)
  if (lang === own) {
    return { ...changes, text_body: tpl.text_body ?? '', text_language: own }
  }
  const translations: SavedTexts['translations'] = {}
  for (const l of TEMPLATE_LANGUAGES) {
    const text = l === lang ? undefined : textIn(tpl, l, shop)
    if (l !== own && text) translations[l] = { subject: text.subject, body: text.body, text_body: text.text_body }
  }
  translations[lang] = { subject: changes.subject, body: changes.body, text_body: tpl.translations?.[lang]?.text_body ?? '', design: changes.design }
  return { subject: tpl.subject, body: tpl.body, text_body: tpl.text_body ?? '', text_language: own, translations }
}

// languageView is the template as the visual editor edits it in lang:
// lang's words in place of its own (empty when missing).
export function languageView(tpl: MessageTemplate, lang: TemplateLanguage, shop: TemplateLanguage): MessageTemplate {
  const text = textIn(tpl, lang, shop)
  return { ...tpl, subject: text?.subject ?? '', body: text?.body ?? '', text_body: text?.text_body ?? '', design: text?.design ?? null }
}

// channelsNeedEmail: the template sends email, so a language needs a body.
export function channelsNeedEmail(channels: MessageChannel[]): boolean {
  return channels.includes('email')
}
