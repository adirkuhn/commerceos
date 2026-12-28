import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { EntityLink } from '../../entities/EntityLink'
import { useDateFormat } from '../../format/DateFormatProvider'
import type { EmailChange } from '../types'

const button = 'px-2.5 py-1 rounded-lg border border-line text-ink-2 hover:bg-hover disabled:opacity-50'

// EmailChangesCard asks for a customer's email to change and lists the
// requests (#344): the new address gets a confirmation link, staff then
// approve the change on the request's own page. canRequest hides the form.
export function EmailChangesCard({ customerId, canRequest, request, list }: {
  customerId: string
  canRequest: boolean
  request: (email: string) => Promise<EmailChange>
  list: () => Promise<EmailChange[]>
}) {
  const { t } = useTranslation('customers')
  const { formatDateTime } = useDateFormat()
  const [changes, setChanges] = useState<EmailChange[]>([])
  const [open, setOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    list().then(c => { if (live) setChanges(c) }, e => { if (live) setError(apiErrorText(e) ?? String(e)) })
    return () => { live = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [customerId, reload])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await request(email.trim())
      setOpen(false)
      setEmail('')
      setReload(r => r + 1)
    } catch (err) {
      setError(apiErrorText(err) ?? String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby="email-changes-title" className="rounded-xl border border-line p-4 space-y-3 text-xs">
      <div className="flex items-center justify-between">
        <h3 id="email-changes-title" className="text-xs font-semibold text-ink">{t('emailChanges.title')}</h3>
        {canRequest && !open && <button type="button" className={button} onClick={() => setOpen(true)}>{t('emailChanges.change')}</button>}
      </div>
      {open && (
        <form className="space-y-1" onSubmit={submit}>
          <label htmlFor="new-email" className="block text-ink-3">{t('emailChanges.newEmail')}</label>
          <div className="flex gap-2">
            <input id="new-email" type="email" required value={email} onChange={e => setEmail(e.target.value)}
              className="flex-1 px-2 py-1.5 rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
            <button type="submit" className={button} disabled={busy || email.trim() === ''}>{t('emailChanges.send')}</button>
            <button type="button" className={button} disabled={busy} onClick={() => setOpen(false)}>{t('emailChanges.cancel')}</button>
          </div>
          <p className="text-ink-4">{t('emailChanges.hint')}</p>
        </form>
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
      {changes.length === 0 ? (
        <p className="text-ink-4">{t('emailChanges.none')}</p>
      ) : (
        <ul className="space-y-1">
          {changes.map(c => (
            <li key={c.id} className="flex justify-between gap-3 text-ink-3">
              <EntityLink type="email-change" id={c.id} className="text-accent truncate">{c.new_email}</EntityLink>
              <span className="shrink-0">{t(`emailChanges.status.${c.status}`)} · {formatDateTime(c.created_at)}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
