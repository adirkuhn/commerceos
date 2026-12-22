import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Ban, MailX, X } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { addIgnoredSender, deleteIgnoredSender, listIgnoredSenders, listSkippedMails, type IgnoredSender, type SkippedMail } from './mailboxApi'

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// What the mailbox leaves out: the senders whose mails are ignored (an
// address or a whole domain), and the mails of the last 90 days that
// became no document -- from an ignored sender, or only text that read
// like no bill. A skipped mail's sender can be ignored from here too.
export function MailFilters({ token }: { token: string }) {
  const { t } = useTranslation('settings')
  const { formatDateTime } = useDateFormat()
  const [ignored, setIgnored] = useState<IgnoredSender[]>([])
  const [skipped, setSkipped] = useState<SkippedMail[]>([])
  const [sender, setSender] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    Promise.all([listIgnoredSenders(token), listSkippedMails(token)])
      .then(([i, s]) => { if (live) { setIgnored(i); setSkipped(s) } })
      .catch(err => { if (live) setError(apiErrorText(err) ?? t('emailIn.filtersLoadFailed')) })
    return () => { live = false }
  }, [token, t])

  async function add(value: string) {
    setBusy(true)
    setError('')
    try {
      const s = await addIgnoredSender(token, value)
      setIgnored(list => list.some(x => x.id === s.id) ? list : [...list, s])
      setSender('')
    } catch (err) {
      setError(apiErrorText(err) ?? t('emailIn.filtersSaveFailed'))
    } finally {
      setBusy(false)
    }
  }

  async function remove(id: string) {
    setBusy(true)
    setError('')
    try {
      await deleteIgnoredSender(token, id)
      setIgnored(list => list.filter(x => x.id !== id))
    } catch (err) {
      setError(apiErrorText(err) ?? t('emailIn.filtersSaveFailed'))
    } finally {
      setBusy(false)
    }
  }

  const isIgnored = (from: string) => {
    const address = (from.match(/<([^>]+)>/)?.[1] ?? from).trim().toLowerCase()
    const domain = address.split('@')[1] ?? ''
    return ignored.some(s => s.sender === address || (s.domain && (domain === s.sender || domain.endsWith(`.${s.sender}`))))
  }

  return (
    <>
      <section className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-labelledby="email-in-ignored">
        <div>
          <h3 id="email-in-ignored" className="text-sm font-semibold text-ink">{t('emailIn.ignoredTitle')}</h3>
          <p className="text-xs text-ink-4">{t('emailIn.ignoredIntro')}</p>
        </div>
        {ignored.length === 0
          ? <p className="text-xs text-ink-3">{t('emailIn.ignoredNone')}</p>
          : (
            <ul className="divide-y divide-line border border-line rounded-lg" data-testid="email-in-ignored-list">
              {ignored.map(s => (
                <li key={s.id} className="flex items-center gap-2 px-3 py-1.5 text-xs text-ink-2">
                  <span className="min-w-0 truncate">{s.sender}</span>
                  <span className="text-2xs text-ink-4">{t(s.domain ? 'emailIn.ignoredDomain' : 'emailIn.ignoredAddress')}</span>
                  <button type="button" onClick={() => { void remove(s.id) }} disabled={busy}
                    aria-label={t('emailIn.ignoredRemove', { sender: s.sender })}
                    className="ml-auto p-1 rounded text-ink-4 hover:text-danger hover:bg-hover disabled:opacity-50">
                    <X size={13} aria-hidden />
                  </button>
                </li>
              ))}
            </ul>
          )}
        <form className="flex gap-2" onSubmit={e => { e.preventDefault(); if (sender.trim()) void add(sender) }}>
          <label htmlFor="email-in-ignore" className="sr-only">{t('emailIn.ignoredAddLabel')}</label>
          <input id="email-in-ignore" className={field} value={sender} onChange={e => { setSender(e.target.value); setError('') }}
            placeholder={t('emailIn.ignoredPlaceholder')} autoComplete="off" />
          <button type="submit" disabled={busy || !sender.trim()}
            className="shrink-0 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">
            {t('emailIn.ignoredAdd')}
          </button>
        </form>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      </section>

      <section className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-labelledby="email-in-skipped">
        <div>
          <h3 id="email-in-skipped" className="text-sm font-semibold text-ink">{t('emailIn.skippedTitle')}</h3>
          <p className="text-xs text-ink-4">{t('emailIn.skippedIntro')}</p>
        </div>
        {skipped.length === 0
          ? <p className="text-xs text-ink-3">{t('emailIn.skippedNone')}</p>
          : (
            <ul className="divide-y divide-line border border-line rounded-lg" data-testid="email-in-skipped-list">
              {skipped.map((m, i) => (
                <li key={`${m.skipped_at}-${i}`} className="flex items-start gap-2 px-3 py-2 text-xs">
                  <MailX size={13} className="text-ink-4 shrink-0 mt-0.5" aria-hidden />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-ink-2">{m.subject || t('emailIn.skippedNoSubject')}</p>
                    <p className="truncate text-ink-4">{m.from} · {formatDateTime(m.received_at ?? m.skipped_at)} · {t(`emailIn.skipReason.${m.reason}`)}</p>
                  </div>
                  {m.from && !isIgnored(m.from) && (
                    <button type="button" onClick={() => { void add(m.from) }} disabled={busy}
                      className="shrink-0 flex items-center gap-1 px-2 py-1 rounded-lg text-2xs text-ink-3 hover:bg-hover disabled:opacity-50">
                      <Ban size={12} aria-hidden /> {t('emailIn.ignoreThisSender')}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
      </section>
    </>
  )
}
