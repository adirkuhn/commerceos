import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { WORKFLOWS_PATH, workflowPath } from '../workflows/paths'
import { listWorkflows, setWorkflowPaymentText } from '../workflows/api'
import { PLACEHOLDERS, unknownPlaceholders } from '../workflows/types'
import { invoicePayment, previewInvoicePayment } from './api'
import type { DraftInput, InvoicePayment } from './types'
import { showApiError } from '../components/common/errorToast'

// The payment text at the foot of an invoice's sheet, as its PDF prints it
// (the server fills in its workflow's text), with a way to its workflow.
// A saved invoice is read by invoiceId, again whenever version changes; an
// invoice being made is filled in from draft as typed (a moment after each
// change; null keeps what shows), with the number and reference it would
// be issued with -- marked as final only once it is.
// While the invoice follows its workflow's text (a draft), clicking the
// text opens that text with its values in braces, to change it in place:
// saved to the workflow, for every invoice following it in that language.
export function PaymentText({ token, invoiceId, version, draft }: {
  token: string
  invoiceId?: string | null
  version?: string
  draft?: DraftInput | null
}) {
  const { t } = useTranslation('workflows')
  const [payment, setPayment] = useState<InvoicePayment | null>(null)
  const [revision, setRevision] = useState(0)
  const [editing, setEditing] = useState(false)
  const typed = draft !== undefined
  const draftKey = draft ? JSON.stringify(draft) : null
  const block = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (typed || !invoiceId) return
    let live = true
    invoicePayment(token, invoiceId).then(p => { if (live) setPayment(p) }).catch(() => { if (live) setPayment(null) })
    return () => { live = false }
  }, [token, invoiceId, version, typed, revision])

  useEffect(() => {
    if (!draftKey) return
    let live = true
    const timer = setTimeout(() => {
      previewInvoicePayment(token, JSON.parse(draftKey) as DraftInput).then(p => { if (live) setPayment(p) }).catch(showApiError)
    }, revision > 0 ? 0 : 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, draftKey, revision])

  function close(saved: boolean) {
    setEditing(false)
    if (saved) setRevision(r => r + 1)
    requestAnimationFrame(() => block.current?.focus())
  }

  if (!payment?.text || (!typed && !invoiceId)) return null
  const open = () => setEditing(true)
  return (
    <section aria-label={t('paymentText')} className="border-t border-line pt-4 space-y-1">
      {editing ? (
        <PaymentTextEditor token={token} payment={payment} onDone={close} />
      ) : payment.editable ? (
        <div ref={block} role="button" tabIndex={0} aria-label={t('inline.change')} title={t('inline.change')} onClick={open}
          onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); open() } }}
          className="-mx-2 rounded-lg px-2 py-1 cursor-text hover:bg-hover focus:outline-none focus-visible:ring-1 focus-visible:ring-focus">
          <p data-testid="payment-text" className="text-sm text-ink-2 whitespace-pre-line">{payment.text}</p>
        </div>
      ) : (
        <p data-testid="payment-text" className="text-sm text-ink-2 whitespace-pre-line">{payment.text}</p>
      )}
      {payment.provisional && !editing && <p className="text-2xs text-ink-4">{t('provisional')}</p>}
      <Link to={payment.workflow_id ? workflowPath(payment.workflow_id) : WORKFLOWS_PATH}
        className="inline-block text-2xs font-medium text-accent hover:underline">
        {t('picker.editIn', { name: payment.workflow_name })}
      </Link>
    </section>
  )
}

// The workflow's text in the invoice's language, being changed in place.
function PaymentTextEditor({ token, payment, onDone }: { token: string; payment: InvoicePayment; onDone: (saved: boolean) => void }) {
  const { t } = useTranslation('workflows')
  const [text, setText] = useState(payment.template)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const area = useRef<HTMLTextAreaElement>(null)
  const unknown = unknownPlaceholders(text)
  const language = t(`languages.${payment.language}`)

  useEffect(() => {
    const el = area.current
    el?.focus()
    el?.setSelectionRange(el.value.length, el.value.length)
  }, [])

  // Puts {name} where the cursor is.
  function insert(name: string) {
    const el = area.current
    const tag = `{${name}}`
    const start = el?.selectionStart ?? text.length
    const end = el?.selectionEnd ?? text.length
    setText(text.slice(0, start) + tag + text.slice(end))
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(start + tag.length, start + tag.length)
    })
  }

  async function save() {
    setSaving(true)
    setError('')
    try {
      const id = payment.workflow_id ?? (await listWorkflows(token)).find(w => w.is_default)?.id
      if (!id) throw new Error(t('inline.failed'))
      await setWorkflowPaymentText(token, id, payment.language, text)
      onDone(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('inline.failed'))
      setSaving(false)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === 'Escape') {
      e.preventDefault()
      onDone(false)
    }
  }

  return (
    <div className="space-y-2 rounded-lg border border-line bg-surface p-3">
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor="payment-text-insert" className="text-2xs font-medium text-ink-4">{t('insert')}</label>
        <select id="payment-text-insert" value="" onChange={e => { if (e.target.value) insert(e.target.value) }}
          className="px-2 py-1 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
          <option value="">{t('insertPick')}</option>
          {PLACEHOLDERS.map(p => <option key={p} value={p}>{t(`placeholders.${p}`)}</option>)}
        </select>
      </div>
      <label htmlFor="payment-text-area" className="sr-only">{t('paymentTextIn', { language })}</label>
      <textarea id="payment-text-area" ref={area} rows={4} maxLength={1000} value={text} onChange={e => setText(e.target.value)} onKeyDown={onKeyDown}
        aria-invalid={unknown.length > 0 || Boolean(error) || undefined} aria-describedby="payment-text-where payment-text-problem"
        className="w-full px-3 py-2 text-sm rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus resize-y" />
      <div id="payment-text-problem">
        {unknown.length > 0 && <p className="text-2xs text-danger">{t('unknown', { names: unknown.map(n => `{${n}}`).join(', ') })}</p>}
        {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      </div>
      <p id="payment-text-where" className="text-2xs text-ink-4">{t('inline.appliesTo', { name: payment.workflow_name, language })}</p>
      <div className="flex gap-2">
        <button type="button" onClick={save} disabled={saving}
          className="px-3 py-1.5 text-xs font-medium rounded-lg bg-accent-solid text-white hover:bg-accent-solid-hover disabled:opacity-50">{t('inline.save')}</button>
        <button type="button" onClick={() => onDone(false)}
          className="px-3 py-1.5 text-xs font-medium rounded-lg border border-line text-ink-2 hover:bg-hover">{t('inline.cancel')}</button>
      </div>
    </div>
  )
}
