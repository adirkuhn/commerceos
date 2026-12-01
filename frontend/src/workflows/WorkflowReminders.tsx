import { useEffect, useRef, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { sampleWorkflowText } from './api'
import {
  REMINDER_PLACEHOLDERS, WORKFLOW_LANGUAGES, unknownPlaceholders,
  type PaymentTexts, type Reminders, type WorkflowLanguage,
} from './types'

const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

export interface ReminderDraft {
  reminders: Reminders
  subjects: PaymentTexts
  texts: PaymentTexts
}

/** A reminder schedule's number is a whole number within its bounds. */
export function reminderNumberBad(value: number, max: number): boolean {
  return !Number.isInteger(value) || value < 1 || value > max
}

// A workflow's payment reminders: whether it sends them by itself and
// when, and the email (subject and text) in each document language, with
// values to put in and the email as a late invoice of the shop's would
// get it.
export function WorkflowReminders({ token, value, standard, onChange }: {
  token: string
  value: ReminderDraft
  standard: { subjects: PaymentTexts; texts: PaymentTexts }
  onChange: (v: ReminderDraft) => void
}) {
  const { t } = useTranslation('workflows')
  const [lang, setLang] = useState<WorkflowLanguage>('en')
  const [sample, setSample] = useState({ subject: '', text: '' })
  const subjectField = useRef<HTMLInputElement>(null)
  const textField = useRef<HTMLTextAreaElement>(null)
  const lastFocus = useRef<'subject' | 'text'>('text')
  const { reminders: r } = value
  const subject = value.subjects[lang] ?? ''
  const text = value.texts[lang] ?? ''
  const unknown = unknownPlaceholders(`${subject} ${text}`, REMINDER_PLACEHOLDERS)

  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      Promise.all([sampleWorkflowText(token, subject, lang, 'reminder'), sampleWorkflowText(token, text, lang, 'reminder')])
        .then(([s, b]) => { if (live) setSample({ subject: s, text: b }) })
        .catch(() => { if (live) setSample({ subject: '', text: '' }) })
    }, 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, subject, text, lang])

  const setSchedule = (patch: Partial<Reminders>) => onChange({ ...value, reminders: { ...r, ...patch } })
  const setSubject = (s: string) => onChange({ ...value, subjects: { ...value.subjects, [lang]: s } })
  const setText = (s: string) => onChange({ ...value, texts: { ...value.texts, [lang]: s } })

  // Puts {name} where the cursor was, in the subject or the text.
  function insert(name: string) {
    const tag = `{${name}}`
    const inSubject = lastFocus.current === 'subject'
    const el = inSubject ? subjectField.current : textField.current
    const current = inSubject ? subject : text
    const start = el?.selectionStart ?? current.length
    const end = el?.selectionEnd ?? current.length
    const next = current.slice(0, start) + tag + current.slice(end)
    if (inSubject) setSubject(next)
    else setText(next)
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(start + tag.length, start + tag.length)
    })
  }

  const numberField = (id: string, key: 'first_after_days' | 'repeat_days' | 'max', max: number) => (
    <div>
      <label htmlFor={id} className={label}>{t(`reminders.${key}`)}</label>
      <input id={id} type="number" min={1} max={max} value={Number.isNaN(r[key]) ? '' : r[key]}
        onChange={e => setSchedule({ [key]: e.target.value === '' ? NaN : Number(e.target.value) })}
        aria-invalid={reminderNumberBad(r[key], max) || undefined}
        className={clsx(field, reminderNumberBad(r[key], max) && 'border-danger')} />
    </div>
  )

  return (
    <section aria-labelledby="workflow-reminders-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
      <h3 id="workflow-reminders-title" className="text-xs font-semibold text-ink">{t('reminders.title')}</h3>
      <label className="flex items-start gap-2 text-xs text-ink-2">
        <input type="checkbox" checked={r.on} onChange={e => setSchedule({ on: e.target.checked })} className="mt-0.5"
          aria-describedby="workflow-reminders-help" />
        <span>{t('reminders.on')}</span>
      </label>
      <p id="workflow-reminders-help" className="text-2xs text-ink-4">{t('reminders.help')}</p>
      <div className="grid gap-3 sm:grid-cols-3">
        {numberField('workflow-reminder-first', 'first_after_days', 365)}
        {numberField('workflow-reminder-repeat', 'repeat_days', 365)}
        {numberField('workflow-reminder-max', 'max', 10)}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
        <h4 className="text-2xs font-semibold text-ink-3">{t('reminders.email')}</h4>
        <div role="tablist" aria-label={t('language')} className="inline-flex rounded-lg border border-line bg-raised p-0.5">
          {WORKFLOW_LANGUAGES.map(l => (
            <button key={l} type="button" role="tab" aria-selected={lang === l} onClick={() => setLang(l)}
              className={clsx('px-2.5 py-1 text-xs rounded-md', lang === l ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3')}>
              {t(`languages.${l}`)}
            </button>
          ))}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor="workflow-reminder-insert" className="text-2xs font-medium text-ink-4">{t('reminders.insert')}</label>
        <select id="workflow-reminder-insert" value="" onChange={e => { if (e.target.value) insert(e.target.value) }}
          className="px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
          <option value="">{t('insertPick')}</option>
          {REMINDER_PLACEHOLDERS.map(p => <option key={p} value={p}>{t(`placeholders.${p}`)}</option>)}
        </select>
        <button type="button" onClick={() => onChange({ ...value, subjects: { ...value.subjects, [lang]: standard.subjects[lang] ?? '' },
          texts: { ...value.texts, [lang]: standard.texts[lang] ?? '' } })}
          className="ml-auto text-2xs font-medium text-accent hover:underline">
          {t('useStandard')}
        </button>
      </div>
      <div>
        <label htmlFor="workflow-reminder-subject" className={label}>{t('reminders.subject')}</label>
        <input id="workflow-reminder-subject" ref={subjectField} maxLength={200} value={subject} onChange={e => setSubject(e.target.value)}
          onFocus={() => { lastFocus.current = 'subject' }} className={field} />
      </div>
      <div>
        <label htmlFor="workflow-reminder-text" className={label}>{t('reminders.text')}</label>
        <textarea id="workflow-reminder-text" ref={textField} rows={7} maxLength={1000} value={text} onChange={e => setText(e.target.value)}
          onFocus={() => { lastFocus.current = 'text' }} aria-invalid={unknown.length > 0 || undefined} className={clsx(field, 'resize-y')} />
      </div>
      {unknown.length > 0 && (
        <p role="alert" className="text-2xs text-danger">{t('unknown', { names: unknown.map(n => `{${n}}`).join(', ') })}</p>
      )}
      <div className="rounded-lg bg-sunken px-3 py-2">
        <p className="text-2xs font-medium text-ink-4 mb-1">{t('reminders.sample')}</p>
        <p data-testid="workflow-reminder-sample-subject" className="text-xs font-semibold text-ink-2">{sample.subject}</p>
        <p data-testid="workflow-reminder-sample" className="mt-1 text-xs text-ink-2 whitespace-pre-line">{sample.text}</p>
      </div>
    </section>
  )
}
