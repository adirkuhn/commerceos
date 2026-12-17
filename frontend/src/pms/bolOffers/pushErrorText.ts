import i18next from 'i18next'

// pushErrorText is the reason a push failed, as an action result carries
// it: the code's text in the admin's language (errors.json) plus Bol's own
// detail, else the message.
export function pushErrorText(e: { code: string; message: string; detail?: string }): string {
  const key = `errors:${e.code}`
  if (!i18next.exists(key)) return e.message
  const text = i18next.t(key as 'errors:INTERNAL')
  return e.detail ? `${text} (${e.detail})` : text
}
