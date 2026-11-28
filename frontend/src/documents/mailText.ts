import i18next from 'i18next'

export type MailKind = 'invoice' | 'creditNote' | 'quote' | 'order'

/**
 * The email a document goes out with by default, in the document's own
 * language (not the screen's): "Invoice 2026-0001 from Example Shop".
 */
export function defaultMail(kind: MailKind, lang: string, vars: { number: string; shop: string; name: string; total: string; due?: string }) {
  const t = i18next.getFixedT(lang, 'documents')
  const greeting = vars.name ? t('mail.greetingNamed', { name: vars.name }) : t('mail.greeting')
  const body = kind === 'invoice' && vars.due ? t('mail.invoiceDue', vars) : t(`mail.${kind}Body`, vars)
  return {
    subject: t(`mail.${kind}Subject`, vars),
    message: [greeting, body, t('mail.closing', vars)].join('\n\n'),
  }
}

/** An amount as written in the document's language. */
export function documentMoney(minor: number, currency: string, lang: string): string {
  try {
    return new Intl.NumberFormat(lang, { style: 'currency', currency: currency || 'EUR' }).format(minor / 100)
  } catch {
    return `${(minor / 100).toFixed(2)} ${currency}`
  }
}

/** A yyyy-mm-dd date as documents print it: dd-mm-yyyy. */
export const documentDate = (iso: string) => iso.slice(0, 10).split('-').reverse().join('-')
