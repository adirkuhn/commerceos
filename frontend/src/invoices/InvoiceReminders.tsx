import { useEffect, useState } from 'react'
import { BellRing } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { listInvoiceReminders, sendInvoiceReminder } from './api'
import type { Invoice, Reminder } from './types'

// The payment reminders sent for an issued invoice, and one sent now by
// hand while it is overdue (its workflow may also send them by itself).
export function InvoiceReminders({ token, invoice }: { token: string; invoice: Pick<Invoice, 'id' | 'overdue' | 'updated_at'> }) {
  const { t } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const [reminders, setReminders] = useState<Reminder[] | null>(null)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listInvoiceReminders(token, invoice.id)
      .then(list => { if (live) setReminders(list) })
      .catch(() => { if (live) setReminders([]) })
    return () => { live = false }
  }, [token, invoice.id, invoice.updated_at])

  const onSend = async () => {
    setSending(true)
    setError('')
    try {
      const sent = await sendInvoiceReminder(token, invoice.id)
      setReminders(list => [...(list ?? []), sent])
    } catch (e) {
      setError(apiErrorText(e) ?? t('reminders.sendFailed'))
    } finally {
      setSending(false)
    }
  }

  if (reminders === null || (!invoice.overdue && reminders.length === 0)) return null
  return (
    <section aria-label={t('reminders.title')} className="rounded-xl border border-line p-4 space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-xs font-semibold text-ink">{t('reminders.title')}</h2>
        {invoice.overdue && (
          <button type="button" onClick={onSend} disabled={sending}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-50">
            <BellRing size={13} /> {sending ? t('reminders.sending') : t('reminders.send')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {reminders.length === 0
        ? <p className="text-xs text-ink-4">{t('reminders.none')}</p>
        : (
          <ol className="space-y-1">
            {reminders.map(r => (
              <li key={r.id} className="text-xs text-ink-2">
                {t('reminders.sent', { number: r.number, date: formatDate(r.sent_at.slice(0, 10)) })}
                {r.manual && <span className="ml-1 text-ink-4">{t('reminders.byHand')}</span>}
              </li>
            ))}
          </ol>
        )}
    </section>
  )
}
