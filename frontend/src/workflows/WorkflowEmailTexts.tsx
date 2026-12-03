import { useEffect, useRef, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { sampleWorkflowText } from './api'
import { WORKFLOW_LANGUAGES, unknownPlaceholders, type PaymentTexts, type QuotePlaceholder, type ReminderPlaceholder, type WorkflowLanguage } from './types'

const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

export interface EmailTexts {
  subjects: PaymentTexts
  texts: PaymentTexts
}

// An email a workflow sends (subject and text) in each document language,
// with values to put in and the email as an invoice of the shop's would
// get it. idPrefix names its fields (e.g. workflow-reminder-subject).
export function WorkflowEmailTexts({ token, idPrefix, title, placeholders, sampleKind, labels, value, standard, onChange }: {
  token: string
  idPrefix: string
  title: string
  placeholders: readonly (ReminderPlaceholder | QuotePlaceholder)[]
  // How the sample is filled in; null shows none (the email is not an
  // invoice's).
  sampleKind: 'payment' | 'reminder' | null
  labels: { insert: string; subject: string; text: string; sample: string }
  value: EmailTexts
  standard: EmailTexts
  onChange: (v: EmailTexts) => void
}) {
  const { t } = useTranslation('workflows')
  const [lang, setLang] = useState<WorkflowLanguage>('en')
  const [sample, setSample] = useState({ subject: '', text: '' })
  const subjectField = useRef<HTMLInputElement>(null)
  const textField = useRef<HTMLTextAreaElement>(null)
  const lastFocus = useRef<'subject' | 'text'>('text')
  const subject = value.subjects[lang] ?? ''
  const text = value.texts[lang] ?? ''
  const unknown = unknownPlaceholders(`${subject} ${text}`, placeholders)

  useEffect(() => {
    if (sampleKind === null) return
    let live = true
    const timer = setTimeout(() => {
      Promise.all([sampleWorkflowText(token, subject, lang, sampleKind), sampleWorkflowText(token, text, lang, sampleKind)])
        .then(([s, b]) => { if (live) setSample({ subject: s, text: b }) })
        .catch(() => { if (live) setSample({ subject: '', text: '' }) })
    }, 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, subject, text, lang, sampleKind])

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

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
        <h4 className="text-2xs font-semibold text-ink-3">{title}</h4>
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
        <label htmlFor={`${idPrefix}-insert`} className="text-2xs font-medium text-ink-4">{labels.insert}</label>
        <select id={`${idPrefix}-insert`} value="" onChange={e => { if (e.target.value) insert(e.target.value) }}
          className="px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
          <option value="">{t('insertPick')}</option>
          {placeholders.map(p => <option key={p} value={p}>{t(`placeholders.${p}`)}</option>)}
        </select>
        <button type="button" onClick={() => onChange({ subjects: { ...value.subjects, [lang]: standard.subjects[lang] ?? '' },
          texts: { ...value.texts, [lang]: standard.texts[lang] ?? '' } })}
          className="ml-auto text-2xs font-medium text-accent hover:underline">
          {t('useStandard')}
        </button>
      </div>
      <div>
        <label htmlFor={`${idPrefix}-subject`} className={label}>{labels.subject}</label>
        <input id={`${idPrefix}-subject`} ref={subjectField} maxLength={200} value={subject} onChange={e => setSubject(e.target.value)}
          onFocus={() => { lastFocus.current = 'subject' }} className={field} />
      </div>
      <div>
        <label htmlFor={`${idPrefix}-text`} className={label}>{labels.text}</label>
        <textarea id={`${idPrefix}-text`} ref={textField} rows={7} maxLength={1000} value={text} onChange={e => setText(e.target.value)}
          onFocus={() => { lastFocus.current = 'text' }} aria-invalid={unknown.length > 0 || undefined} className={clsx(field, 'resize-y')} />
      </div>
      {unknown.length > 0 && (
        <p role="alert" className="text-2xs text-danger">{t('unknown', { names: unknown.map(n => `{${n}}`).join(', ') })}</p>
      )}
      {sampleKind !== null && (
        <div className="rounded-lg bg-sunken px-3 py-2">
          <p className="text-2xs font-medium text-ink-4 mb-1">{labels.sample}</p>
          <p data-testid={`${idPrefix}-sample-subject`} className="text-xs font-semibold text-ink-2">{sample.subject}</p>
          <p data-testid={`${idPrefix}-sample`} className="mt-1 text-xs text-ink-2 whitespace-pre-line">{sample.text}</p>
        </div>
      )}
    </>
  )
}
