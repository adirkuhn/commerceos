import { useEffect, useState, type FormEvent } from 'react'
import clsx from 'clsx'
import { Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { PLACEHOLDERS } from '../workflows/types'
import { invoiceEmail, sendInvoice } from './api'
import type { Invoice, InvoiceEmail, InvoiceSend, SendMethod } from './types'

const MAX_RECIPIENTS = 10
const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

/** text with each {name} it knows a value for filled in; others stay as typed. */
export function fillPlaceholders(text: string, values: Record<string, string>): string {
  return text.replace(/\{([a-z_]+)\}/g, (all, name: string) => values[name] ?? all)
}

/** A datetime-local value an hour from now, on the quarter hour. */
function inAnHour(now = new Date()): string {
  const d = new Date(now.getTime() + 60 * 60 * 1000)
  d.setMinutes(Math.ceil(d.getMinutes() / 15) * 15, 0, 0)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

// Sending an issued invoice: by email (now or at a time picked), or
// marking it as sent when the shop sent it itself. Peppol is shown but not
// available yet. The email starts as the invoice's workflow's, in the
// invoice's language; its placeholders are filled in when it goes out,
// and the preview shows it as the customer would get it.
export function SendInvoiceForm({ token, invoice, method: initialMethod = 'email', fallback, onClose, onSent }: {
  token: string
  invoice: Invoice
  method?: SendMethod
  // The subject and message to start from instead of the workflow's (a
  // credit note's own words).
  fallback?: { subject: string; message: string }
  onClose: () => void
  onSent: (s: InvoiceSend) => void
}) {
  const { t } = useTranslation('invoices')
  const [method, setMethod] = useState<SendMethod>(initialMethod)
  const [email, setEmail] = useState<InvoiceEmail | null>(null)
  const [to, setTo] = useState<string[]>([invoice.bill_to.email ?? ''])
  const [subject, setSubject] = useState('')
  const [body, setBody] = useState('')
  const [ubl, setUbl] = useState(false)
  const [later, setLater] = useState(false)
  const [at, setAt] = useState(inAnHour)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const isCreditNote = invoice.credits_invoice_id !== null
  const title = t(isCreditNote ? 'send.titleCreditNote' : 'send.title', { number: invoice.number })

  useEffect(() => {
    let live = true
    invoiceEmail(token, invoice.id).then(e => {
      if (!live) return
      setEmail(e)
      if (e.to.length > 0) setTo(e.to)
      setSubject(fallback?.subject ?? e.subject)
      setBody(fallback?.message ?? e.body)
    }).catch(err => {
      if (!live) return
      setSubject(fallback?.subject ?? '')
      setBody(fallback?.message ?? '')
      setError(apiErrorText(err) ?? t('send.loadFailed'))
    })
    return () => { live = false }
  }, [token, invoice.id, fallback?.subject, fallback?.message, t])

  const setAddress = (i: number, v: string) => setTo(list => list.map((x, n) => (n === i ? v : x)))

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      const sent = await sendInvoice(token, invoice.id, method === 'manual'
        ? { method }
        : {
            method, recipients: to.map(x => x.trim()).filter(Boolean), subject, body, attach_ubl: ubl,
            scheduled_for: later ? new Date(at).toISOString() : null,
          })
      onSent(sent)
    } catch (err) {
      setError(apiErrorText(err) ?? t('send.failed'))
    } finally {
      setBusy(false)
    }
  }

  const values = email?.values ?? {}
  const methodCard = (m: SendMethod | 'peppol', disabled = false) => (
    <label className={clsx('flex flex-col gap-1 rounded-lg border p-3 text-xs',
      disabled ? 'border-line opacity-60 cursor-not-allowed' : 'cursor-pointer hover:bg-hover',
      method === m ? 'border-accent ring-1 ring-accent' : 'border-line')}>
      <span className="flex items-center justify-between gap-2 font-semibold text-ink">
        {t(`send.method.${m}`)}
        <input type="radio" name="send-method" value={m} checked={method === m} disabled={disabled}
          onChange={() => { if (m !== 'peppol') setMethod(m) }} />
      </span>
      <span className="text-2xs text-ink-3">{t(`send.method.${m}Text`)}</span>
      {disabled && <span className="text-2xs font-medium text-ink-4">{t('send.notYet')}</span>}
    </label>
  )

  return (
    <Dialog onClose={onClose} dismissible={!busy} label={title} className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={busy ? undefined : onClose} />
      <form onSubmit={submit} noValidate className="relative w-full max-w-2xl max-h-[90vh] overflow-y-auto bg-raised rounded-xl shadow-2xl border border-line p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-ink">{title}</h3>
          <button type="button" onClick={onClose} disabled={busy} aria-label={t('send.cancel')}><X size={14} className="text-ink-4" /></button>
        </div>

        <div role="radiogroup" aria-label={t('send.how')} className="grid gap-2 sm:grid-cols-3">
          {methodCard('email')}
          {methodCard('peppol', true)}
          {methodCard('manual')}
        </div>

        {method === 'email' && <>
          <fieldset className="space-y-1.5">
            <legend className={label}>{t('send.to')}</legend>
            {to.map((addr, i) => (
              <div key={i} className="flex items-center gap-2">
                <input type="email" value={addr} onChange={e => setAddress(i, e.target.value)} maxLength={320}
                  aria-label={t('send.address', { n: i + 1 })} className={field} />
                {to.length > 1 && (
                  <button type="button" onClick={() => setTo(list => list.filter((_, n) => n !== i))}
                    aria-label={t('send.removeAddress', { n: i + 1 })} className="p-1.5 rounded-lg text-ink-4 hover:bg-hover"><X size={13} /></button>
                )}
              </div>
            ))}
            {to.length < MAX_RECIPIENTS && (
              <button type="button" onClick={() => setTo(list => [...list, ''])}
                className="flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
                <Plus size={11} /> {t('send.addAddress')}
              </button>
            )}
          </fieldset>
          <div>
            <label htmlFor="send-subject" className={label}>{t('send.subject')}</label>
            <input id="send-subject" maxLength={200} value={subject} onChange={e => setSubject(e.target.value)} className={field} />
          </div>
          <div>
            <label htmlFor="send-body" className={label}>{t('send.message')}</label>
            <textarea id="send-body" rows={8} maxLength={10000} value={body} onChange={e => setBody(e.target.value)}
              aria-describedby="send-body-help" className={clsx(field, 'resize-y')} />
            <p id="send-body-help" className="mt-1 text-2xs text-ink-4">
              {t('send.placeholders', { names: PLACEHOLDERS.map(p => `{${p}}`).join(', ') })}
            </p>
          </div>
          <div className="rounded-lg bg-sunken px-3 py-2">
            <p className="text-2xs font-medium text-ink-4 mb-1">{t('send.preview')}</p>
            <p data-testid="send-preview-subject" className="text-xs font-semibold text-ink-2">{fillPlaceholders(subject, values)}</p>
            <p data-testid="send-preview" className="mt-1 text-xs text-ink-2 whitespace-pre-line">{fillPlaceholders(body, values)}</p>
          </div>
          <label className="flex items-start gap-2 text-xs text-ink-2">
            <input type="checkbox" role="switch" checked={ubl} onChange={e => setUbl(e.target.checked)} aria-describedby="send-ubl-help" className="mt-0.5" />
            <span>{t('send.ubl')}</span>
          </label>
          <p id="send-ubl-help" className="-mt-2 ml-5 text-2xs text-ink-4">{t('send.ublHelp')}</p>
          <fieldset className="space-y-1.5">
            <legend className={label}>{t('send.when')}</legend>
            <label className="flex items-center gap-2 text-xs text-ink-2">
              <input type="radio" name="send-when" checked={!later} onChange={() => setLater(false)} /> {t('send.now')}
            </label>
            <label className="flex flex-wrap items-center gap-2 text-xs text-ink-2">
              <input type="radio" name="send-when" checked={later} onChange={() => setLater(true)} /> {t('send.later')}
              {later && (
                <input type="datetime-local" value={at} onChange={e => setAt(e.target.value)} aria-label={t('send.at')}
                  className="px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink" />
              )}
            </label>
          </fieldset>
        </>}

        {method === 'manual' && <p className="text-xs text-ink-3">{t('send.manualText')}</p>}

        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={busy}
            className="px-3 py-2 rounded-lg border border-line text-xs font-semibold text-ink-2 hover:bg-hover">{t('send.cancel')}</button>
          <button type="submit" disabled={busy}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('send.busy') : method === 'manual' ? t('send.markSent') : later ? t('send.plan') : t('send.sendNow')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
