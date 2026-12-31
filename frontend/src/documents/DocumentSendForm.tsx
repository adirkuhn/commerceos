import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import clsx from 'clsx'
import { Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { TEMPLATES_PATH } from '../messagecenter/messageCenterPaths'
import { apiErrorText } from '../api/apiErrorText'
import { CodedApiError } from '../api/codedApiError'
import { Dialog } from '../components/common/Dialog'
import { newSendKey } from './sendOnce'

export type DocumentSendMethod = 'email' | 'manual'

// What the form asks the server to do.
export interface DocumentSendRequest {
  method: DocumentSendMethod
  recipients?: string[]
  subject?: string
  body?: string
  // Send the email then instead of now.
  scheduled_for?: string | null
  // One user action sends once: a repeat (a double click, a retry after
  // the connection dropped) gets the first send back.
  idempotency_key?: string
}

// The email the form starts from: to whom, its words, and (when its text
// may name placeholders) what each stands for, for the preview.
export interface DocumentEmailStart {
  to: string[]
  subject: string
  body: string
  values?: Record<string, string>
  // The Message Center template the words are from (#409); the form
  // links to where the shop edits it.
  template_key?: string
}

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

// Sending a document (an invoice, a quote, an order confirmation): by
// email to one or more addresses, now or at a time picked, or marking it
// as sent when the shop sent it itself. The email starts as load gives it;
// fallback words replace its subject and message.
export function DocumentSendForm({ title, initialTo, load, fallback, method: initialMethod = 'email', peppol = false,
  placeholders, emailExtra, manualText, failedText, onSubmit, onClose }: {
  title: string
  // The addresses shown until load answers.
  initialTo: string[]
  load: () => Promise<DocumentEmailStart>
  fallback?: { subject: string; message: string }
  method?: DocumentSendMethod
  // Show Peppol as a way to send that is not available yet.
  peppol?: boolean
  // The placeholders the text may name (with a preview filled in); none
  // for a document whose email is sent as written.
  placeholders?: readonly string[]
  // More email options (an invoice's UBL file).
  emailExtra?: ReactNode
  // What marking as sent does, in the document's words.
  manualText?: string
  failedText?: string
  onSubmit: (req: DocumentSendRequest) => Promise<void>
  onClose: () => void
}) {
  const { t } = useTranslation('documents')
  const [method, setMethod] = useState<DocumentSendMethod>(initialMethod)
  const [values, setValues] = useState<Record<string, string>>({})
  const [fromTemplate, setFromTemplate] = useState(false)
  const [to, setTo] = useState<string[]>(initialTo.length > 0 ? initialTo : [''])
  const [subject, setSubject] = useState('')
  const [body, setBody] = useState('')
  const [later, setLater] = useState(false)
  const [at, setAt] = useState(inAnHour)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // This send's key: kept while its outcome is unknown (the connection
  // dropped), new once the server answered with a refusal or a failure.
  const key = useRef(newSendKey())

  useEffect(() => {
    let live = true
    load().then(e => {
      if (!live) return
      setValues(e.values ?? {})
      setFromTemplate(!fallback && !!e.template_key)
      if (e.to.length > 0) setTo(e.to)
      setSubject(fallback?.subject ?? e.subject)
      setBody(fallback?.message ?? e.body)
    }).catch(err => {
      if (!live) return
      setSubject(fallback?.subject ?? '')
      setBody(fallback?.message ?? '')
      setError(apiErrorText(err) ?? t('sendForm.loadFailed'))
    })
    return () => { live = false }
    // load is the caller's; it changes with the document it loads.
  }, [fallback?.subject, fallback?.message, t]) // eslint-disable-line react-hooks/exhaustive-deps

  const setAddress = (i: number, v: string) => setTo(list => list.map((x, n) => (n === i ? v : x)))

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    const idempotency_key = key.current
    try {
      await onSubmit(method === 'manual'
        ? { method, idempotency_key }
        : { method, recipients: to.map(x => x.trim()).filter(Boolean), subject, body, scheduled_for: later ? new Date(at).toISOString() : null, idempotency_key })
    } catch (err) {
      if (err instanceof CodedApiError) key.current = newSendKey()
      setError(apiErrorText(err) ?? failedText ?? t('sendForm.failed'))
    } finally {
      setBusy(false)
    }
  }

  const methodCard = (m: DocumentSendMethod | 'peppol', disabled = false) => (
    <label className={clsx('flex flex-col gap-1 rounded-lg border p-3 text-xs',
      disabled ? 'border-line opacity-60 cursor-not-allowed' : 'cursor-pointer hover:bg-hover',
      method === m ? 'border-accent ring-1 ring-accent' : 'border-line')}>
      <span className="flex items-center justify-between gap-2 font-semibold text-ink">
        {t(`sendForm.method.${m}`)}
        <input type="radio" name="send-method" value={m} checked={method === m} disabled={disabled}
          onChange={() => { if (m !== 'peppol') setMethod(m) }} />
      </span>
      <span className="text-2xs text-ink-3">{t(`sendForm.method.${m}Text`)}</span>
      {disabled && <span className="text-2xs font-medium text-ink-4">{t('sendForm.notYet')}</span>}
    </label>
  )

  return (
    <Dialog onClose={onClose} dismissible={!busy} label={title} className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={busy ? undefined : onClose} />
      <form onSubmit={submit} noValidate className="relative w-full max-w-2xl max-h-[90vh] overflow-y-auto bg-raised rounded-xl shadow-2xl border border-line p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-ink">{title}</h3>
          <button type="button" onClick={onClose} disabled={busy} aria-label={t('sendForm.cancel')}><X size={14} className="text-ink-4" /></button>
        </div>

        <div role="radiogroup" aria-label={t('sendForm.how')} className={clsx('grid gap-2', peppol ? 'sm:grid-cols-3' : 'sm:grid-cols-2')}>
          {methodCard('email')}
          {peppol && methodCard('peppol', true)}
          {methodCard('manual')}
        </div>

        {method === 'email' && <>
          <fieldset className="space-y-1.5">
            <legend className={label}>{t('sendForm.to')}</legend>
            {to.map((addr, i) => (
              <div key={i} className="flex items-center gap-2">
                <input type="email" value={addr} onChange={e => setAddress(i, e.target.value)} maxLength={320}
                  aria-label={t('sendForm.address', { n: i + 1 })} className={field} />
                {to.length > 1 && (
                  <button type="button" onClick={() => setTo(list => list.filter((_, n) => n !== i))}
                    aria-label={t('sendForm.removeAddress', { n: i + 1 })} className="p-1.5 rounded-lg text-ink-4 hover:bg-hover"><X size={13} /></button>
                )}
              </div>
            ))}
            {to.length < MAX_RECIPIENTS && (
              <button type="button" onClick={() => setTo(list => [...list, ''])}
                className="flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
                <Plus size={11} /> {t('sendForm.addAddress')}
              </button>
            )}
          </fieldset>
          <div>
            <label htmlFor="send-subject" className={label}>{t('sendForm.subject')}</label>
            <input id="send-subject" maxLength={200} value={subject} onChange={e => setSubject(e.target.value)} className={field} />
          </div>
          <div>
            <label htmlFor="send-body" className={label}>{t('sendForm.message')}</label>
            <textarea id="send-body" rows={8} maxLength={10000} value={body} onChange={e => setBody(e.target.value)}
              aria-describedby={placeholders ? 'send-body-help' : undefined} className={clsx(field, 'resize-y')} />
            {placeholders && (
              <p id="send-body-help" className="mt-1 text-2xs text-ink-4">
                {t('sendForm.placeholders', { names: placeholders.map(p => `{${p}}`).join(', ') })}
              </p>
            )}
          </div>
          {placeholders && (
            <div className="rounded-lg bg-sunken px-3 py-2">
              <p className="text-2xs font-medium text-ink-4 mb-1">{t('sendForm.preview')}</p>
              <p data-testid="send-preview-subject" className="text-xs font-semibold text-ink-2">{fillPlaceholders(subject, values)}</p>
              <p data-testid="send-preview" className="mt-1 text-xs text-ink-2 whitespace-pre-line">{fillPlaceholders(body, values)}</p>
            </div>
          )}
          {fromTemplate && (
            <p className="text-2xs text-ink-4">
              {t('sendForm.fromTemplate')}{' '}
              <Link to={TEMPLATES_PATH} className="text-accent hover:underline">{t('sendForm.editTemplate')}</Link>
            </p>
          )}
          {emailExtra}
          <fieldset className="space-y-1.5">
            <legend className={label}>{t('sendForm.when')}</legend>
            <label className="flex items-center gap-2 text-xs text-ink-2">
              <input type="radio" name="send-when" checked={!later} onChange={() => setLater(false)} /> {t('sendForm.now')}
            </label>
            <label className="flex flex-wrap items-center gap-2 text-xs text-ink-2">
              <input type="radio" name="send-when" checked={later} onChange={() => setLater(true)} /> {t('sendForm.later')}
              {later && (
                <input type="datetime-local" value={at} onChange={e => setAt(e.target.value)} aria-label={t('sendForm.at')}
                  className="px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink" />
              )}
            </label>
          </fieldset>
        </>}

        {method === 'manual' && <p className="text-xs text-ink-3">{manualText ?? t('sendForm.manualText')}</p>}

        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={busy}
            className="px-3 py-2 rounded-lg border border-line text-xs font-semibold text-ink-2 hover:bg-hover">{t('sendForm.cancel')}</button>
          <button type="submit" disabled={busy}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('sendForm.busy') : method === 'manual' ? t('sendForm.markSent') : later ? t('sendForm.plan') : t('sendForm.sendNow')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
