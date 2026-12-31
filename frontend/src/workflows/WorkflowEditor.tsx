import { useEffect, useRef, useState, type FormEvent } from 'react'
import clsx from 'clsx'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { MessageCenterNote } from './MessageCenterNote'
import { apiErrorText } from '../api/apiErrorText'
import { createWorkflow, nextWorkflowNumber, sampleWorkflowText, updateWorkflow } from './api'
import {
  NUMBER_TOKENS, PLACEHOLDERS, STANDARD_NUMBER_FORMAT, STANDARD_QUOTE_SETTINGS, STANDARD_REMINDERS, WORKFLOW_LANGUAGES, ownTexts, paymentText, textsOrStandard,
  unknownPlaceholders, type PaymentTexts, type Workflow, type WorkflowLanguage,
} from './types'
import { WorkflowReminders, reminderNumberBad, type ReminderDraft } from './WorkflowReminders'
import { WorkflowEmailTexts, type EmailTexts } from './WorkflowEmailTexts'
import { WorkflowQuotes, quoteDaysBad, type QuoteDraft } from './WorkflowQuotes'
import { SenderPicker } from '../senders/SenderPicker'
import { setWorkflowSender } from '../senders/api'
import { WorkflowOrderRules } from './WorkflowOrderRules'
import { OrderRuleSettings } from './OrderRuleSettings'

const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

// A workflow being made or changed: its name, payment term, how its
// invoices are numbered (with the next number it would give), and the
// payment text under its invoices in each document language, with values
// to put in the text and the text as an invoice of the shop's would show
// it; and its payment reminders. The payment text and the invoice email
// each have a second version for invoices with nothing left to pay
// (Unpaid / Paid).
export function WorkflowEditor({ token, workflow, standardTexts, standardReminders = { subjects: {}, texts: {} }, standardEmail = { subjects: {}, texts: {} },
  standardPaidTexts = {}, standardPaidEmail = { subjects: {}, texts: {} }, standardQuoteEmail = { subjects: {}, texts: {} }, onSaved, onBack }: {
  token: string
  workflow: Workflow | null
  standardTexts: PaymentTexts
  standardPaidTexts?: PaymentTexts
  standardPaidEmail?: EmailTexts
  standardReminders?: { subjects: PaymentTexts; texts: PaymentTexts }
  standardEmail?: EmailTexts
  standardQuoteEmail?: EmailTexts
  onSaved: (w: Workflow) => void
  onBack: () => void
}) {
  const { t } = useTranslation(['workflows', 'senders'])
  const [name, setName] = useState(workflow?.name ?? '')
  const [term, setTerm] = useState(String(workflow?.payment_term_days ?? 14))
  const [format, setFormat] = useState(workflow?.number_format ?? STANDARD_NUMBER_FORMAT)
  const [next, setNext] = useState<{ number: string } | { problem: string } | null>(null)
  const [texts, setTexts] = useState<PaymentTexts>(() => Object.fromEntries(WORKFLOW_LANGUAGES.map(l =>
    [l, workflow ? paymentText(workflow, l) : standardTexts[l] ?? ''])))
  const [reminders, setReminders] = useState<ReminderDraft>(() => ({
    reminders: workflow?.reminders ?? STANDARD_REMINDERS,
    subjects: textsOrStandard(workflow?.reminder_subjects, standardReminders.subjects),
    texts: textsOrStandard(workflow?.reminder_texts, standardReminders.texts),
  }))
  const [paidTexts, setPaidTexts] = useState<PaymentTexts>(() => textsOrStandard(workflow?.paid_payment_texts, standardPaidTexts))
  const [textsPaid, setTextsPaid] = useState(false)
  const [email, setEmail] = useState<EmailTexts>(() => ({
    subjects: textsOrStandard(workflow?.email_subjects, standardEmail.subjects),
    texts: textsOrStandard(workflow?.email_texts, standardEmail.texts),
  }))
  const [paidEmail, setPaidEmail] = useState<EmailTexts>(() => ({
    subjects: textsOrStandard(workflow?.paid_email_subjects, standardPaidEmail.subjects),
    texts: textsOrStandard(workflow?.paid_email_texts, standardPaidEmail.texts),
  }))
  const [emailPaid, setEmailPaid] = useState(false)
  const [quotes, setQuotes] = useState<QuoteDraft>(() => {
    const settings = workflow?.quotes ?? STANDARD_QUOTE_SETTINGS
    return {
      settings, days: String(settings.link_days),
      email: { subjects: textsOrStandard(workflow?.quote_email_subjects, standardQuoteEmail.subjects), texts: textsOrStandard(workflow?.quote_email_texts, standardQuoteEmail.texts) },
    }
  })
  const quotesBad = quotes.settings.signing && (quoteDaysBad(quotes.days) || (quotes.settings.auto_order && !quotes.settings.order_warehouse_id))
  const [lang, setLang] = useState<WorkflowLanguage>('en')
  const [sample, setSample] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const area = useRef<HTMLTextAreaElement>(null)
  const formatField = useRef<HTMLInputElement>(null)
  const text = (textsPaid ? paidTexts : texts)[lang] ?? ''
  const unknown = unknownPlaceholders(text)
  const termNumber = Number(term)
  const termBad = term.trim() === '' || !Number.isInteger(termNumber) || termNumber < 0 || termNumber > 365
  const r = reminders.reminders
  const remindersBad = reminderNumberBad(r.first_after_days, 365) || reminderNumberBad(r.repeat_days, 365) || reminderNumberBad(r.max, 10)

  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      sampleWorkflowText(token, text, lang).then(s => { if (live) setSample(s) }).catch(() => { if (live) setSample('') })
    }, 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, text, lang])

  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      nextWorkflowNumber(token, format.trim())
        .then(number => { if (live) setNext({ number }) })
        .catch(err => { if (live) setNext({ problem: apiErrorText(err) ?? t('numberFormatBad') }) })
    }, 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, format, t])

  // Puts a number part where the cursor is in the format.
  function insertToken(tok: string) {
    const el = formatField.current
    const start = el?.selectionStart ?? format.length
    const end = el?.selectionEnd ?? format.length
    setFormat(format.slice(0, start) + tok + format.slice(end))
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(start + tok.length, start + tok.length)
    })
  }

  const setText = (value: string) => (textsPaid ? setPaidTexts : setTexts)(ts => ({ ...ts, [lang]: value }))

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

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (termBad || remindersBad || quotesBad) return
    setSaving(true)
    setError('')
    const input = {
      name: name.trim(), payment_term_days: termNumber, number_format: format.trim() || STANDARD_NUMBER_FORMAT,
      payment_texts: ownTexts(texts, standardTexts),
      reminders: reminders.reminders,
      reminder_subjects: ownTexts(reminders.subjects, standardReminders.subjects),
      reminder_texts: ownTexts(reminders.texts, standardReminders.texts),
      email_subjects: ownTexts(email.subjects, standardEmail.subjects),
      email_texts: ownTexts(email.texts, standardEmail.texts),
      paid_payment_texts: ownTexts(paidTexts, standardPaidTexts),
      paid_email_subjects: ownTexts(paidEmail.subjects, standardPaidEmail.subjects),
      paid_email_texts: ownTexts(paidEmail.texts, standardPaidEmail.texts),
      // Answering online off keeps the rest as it was, ready for when it is on again.
      quotes: quotes.settings.signing
        ? { ...quotes.settings, link_days: Number(quotes.days), order_warehouse_id: quotes.settings.auto_order ? quotes.settings.order_warehouse_id : null }
        : { ...quotes.settings, auto_order: false, link_days: quoteDaysBad(quotes.days) ? 30 : Number(quotes.days) },
      quote_email_subjects: ownTexts(quotes.email.subjects, standardQuoteEmail.subjects),
      quote_email_texts: ownTexts(quotes.email.texts, standardQuoteEmail.texts),
    }
    try {
      onSaved(workflow ? await updateWorkflow(token, workflow.id, input) : await createWorkflow(token, input))
    } catch (err) {
      setError(apiErrorText(err) ?? t('saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form onSubmit={submit} className="max-w-3xl space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <button type="button" onClick={onBack} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('back')}
          </button>
          <h2 className="text-base font-semibold text-ink">{workflow ? workflow.name : t('newTitle')}</h2>
        </div>
        <button type="submit" disabled={saving}
          className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
          {saving ? t('saving') : t('save')}
        </button>
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}

      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_10rem]">
        <div>
          <label htmlFor="workflow-name" className={label}>{t('name')}</label>
          <input id="workflow-name" required maxLength={80} value={name} onChange={e => setName(e.target.value)} className={field} />
        </div>
        <div>
          <label htmlFor="workflow-term" className={label}>{t('paymentTerm')}</label>
          <input id="workflow-term" inputMode="numeric" value={term} onChange={e => setTerm(e.target.value)}
            aria-invalid={termBad || undefined} aria-describedby="workflow-term-help" className={clsx(field, termBad && 'border-danger')} />
          <p id="workflow-term-help" className="mt-1 text-2xs text-ink-4">{t('paymentTermHelp')}</p>
        </div>
      </div>

      <section aria-labelledby="workflow-number-title" className="space-y-2 rounded-xl border border-line bg-surface p-4">
        <h3 id="workflow-number-title" className="text-xs font-semibold text-ink">{t('numbering')}</h3>
        <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] sm:items-start">
          <div>
            <label htmlFor="workflow-format" className={label}>{t('numberFormat')}</label>
            <input id="workflow-format" ref={formatField} maxLength={40} value={format} onChange={e => setFormat(e.target.value)}
              spellCheck={false} aria-invalid={(next !== null && 'problem' in next) || undefined} aria-describedby="workflow-format-help workflow-next"
              className={clsx(field, 'font-mono', next !== null && 'problem' in next && 'border-danger')} />
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
              <span className="text-2xs text-ink-4">{t('insert')}</span>
              {NUMBER_TOKENS.map(tok => (
                <button key={tok} type="button" onClick={() => insertToken(tok)}
                  className="px-1.5 py-0.5 rounded-md border border-line font-mono text-2xs text-ink-3 hover:bg-hover">{tok}</button>
              ))}
            </div>
          </div>
          <div className="rounded-lg bg-sunken px-3 py-2">
            <p className="text-2xs font-medium text-ink-4 mb-1">{t('nextNumber')}</p>
            <p id="workflow-next" data-testid="workflow-next-number" aria-live="polite"
              className={clsx('text-xs', next !== null && 'problem' in next ? 'text-danger' : 'font-mono text-ink-2')}>
              {next === null ? '' : 'number' in next ? next.number : next.problem}
            </p>
          </div>
        </div>
        <p id="workflow-format-help" className="text-2xs text-ink-4">{t('numberFormatHelp')}</p>
      </section>

      <section aria-labelledby="workflow-text-title" className="space-y-2 rounded-xl border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 id="workflow-text-title" className="text-xs font-semibold text-ink">{t('paymentText')}</h3>
          <PaidTabs paid={textsPaid} onChange={setTextsPaid} />
          <div role="tablist" aria-label={t('language')} className="inline-flex rounded-lg border border-line bg-raised p-0.5">
            {WORKFLOW_LANGUAGES.map(l => (
              <button key={l} type="button" role="tab" aria-selected={lang === l} onClick={() => setLang(l)}
                className={clsx('px-2.5 py-1 text-xs rounded-md', lang === l ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3')}>
                {t(`languages.${l}`)}
              </button>
            ))}
          </div>
        </div>
        <p className="text-2xs text-ink-4">{t(textsPaid ? 'paidPaymentTextHelp' : 'paymentTextHelp')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor="workflow-insert" className="text-2xs font-medium text-ink-4">{t('insert')}</label>
          <select id="workflow-insert" value="" onChange={e => { if (e.target.value) insert(e.target.value) }}
            className="px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
            <option value="">{t('insertPick')}</option>
            {PLACEHOLDERS.map(p => <option key={p} value={p}>{t(`placeholders.${p}`)}</option>)}
          </select>
          <button type="button" onClick={() => setText((textsPaid ? standardPaidTexts : standardTexts)[lang] ?? '')}
            className="ml-auto text-2xs font-medium text-accent hover:underline">
            {t('useStandard')}
          </button>
        </div>
        <label htmlFor="workflow-text" className="sr-only">{t(textsPaid ? 'paidPaymentTextIn' : 'paymentTextIn', { language: t(`languages.${lang}`) })}</label>
        <textarea id="workflow-text" ref={area} rows={4} maxLength={1000} value={text} onChange={e => setText(e.target.value)}
          aria-invalid={unknown.length > 0 || undefined} aria-describedby="workflow-text-problem" className={clsx(field, 'resize-y')} />
        {unknown.length > 0 && (
          <p id="workflow-text-problem" role="alert" className="text-2xs text-danger">
            {t('unknown', { names: unknown.map(n => `{${n}}`).join(', ') })}
          </p>
        )}
        <div className="rounded-lg bg-sunken px-3 py-2">
          <p className="text-2xs font-medium text-ink-4 mb-1">{t('sample')}</p>
          <p data-testid="workflow-sample" className="text-xs text-ink-2 whitespace-pre-line">{sample}</p>
        </div>
      </section>

      <section aria-labelledby="workflow-email-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 id="workflow-email-title" className="text-xs font-semibold text-ink">{t('email.title')}</h3>
          <PaidTabs paid={emailPaid} onChange={setEmailPaid} />
        </div>
        <p className="text-2xs text-ink-4">{t(emailPaid ? 'email.paidHelp' : 'email.help')}</p>
        <MessageCenterNote />
        {emailPaid
          ? <WorkflowEmailTexts key="paid" token={token} idPrefix="workflow-paid-email" title={t('email.paidEmail')} placeholders={PLACEHOLDERS} sampleKind="payment"
              labels={{ insert: t('email.insert'), subject: t('email.subject'), text: t('email.text'), sample: t('email.sample') }}
              value={paidEmail} standard={standardPaidEmail} onChange={setPaidEmail} />
          : <WorkflowEmailTexts key="unpaid" token={token} idPrefix="workflow-email" title={t('email.email')} placeholders={PLACEHOLDERS} sampleKind="payment"
              labels={{ insert: t('email.insert'), subject: t('email.subject'), text: t('email.text'), sample: t('email.sample') }}
              value={email} standard={standardEmail} onChange={setEmail} />}
      </section>

      <WorkflowReminders token={token} value={reminders} standard={standardReminders} onChange={setReminders} />

      <WorkflowQuotes token={token} value={quotes} standard={standardQuoteEmail} onChange={setQuotes} />

      {workflow && (
        <section aria-labelledby="workflow-sender-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
          <h3 id="workflow-sender-title" className="text-xs font-semibold text-ink">{t('senders:workflow.title')}</h3>
          <p className="text-2xs text-ink-4">{t('senders:workflow.help')}</p>
          <SenderPicker token={token} id="workflow-sender" value={workflow.sender_identity_id ?? null} emptyLabel={t('senders:picker.company')}
            onSave={async id => { onSaved(await setWorkflowSender(token, workflow.id, id) as Workflow) }} />
        </section>
      )}

      {workflow && <WorkflowOrderRules token={token} workflowId={workflow.id} />}
      {workflow && <OrderRuleSettings token={token} />}
    </form>
  )
}

// PaidTabs switches between the texts for invoices still to pay and
// those with nothing left to pay.
function PaidTabs({ paid, onChange }: { paid: boolean; onChange: (paid: boolean) => void }) {
  const { t } = useTranslation('workflows')
  return (
    <div role="tablist" aria-label={t('paidState.label')} className="inline-flex rounded-lg border border-line bg-raised p-0.5">
      {([false, true] as const).map(p => (
        <button key={String(p)} type="button" role="tab" aria-selected={paid === p} onClick={() => onChange(p)}
          className={clsx('px-2.5 py-1 text-xs rounded-md', paid === p ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3')}>
          {t(p ? 'paidState.paid' : 'paidState.unpaid')}
        </button>
      ))}
    </div>
  )
}
