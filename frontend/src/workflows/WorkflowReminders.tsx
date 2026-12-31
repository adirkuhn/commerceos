import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { MessageCenterNote } from './MessageCenterNote'
import { REMINDER_PLACEHOLDERS, type PaymentTexts, type Reminders } from './types'
import { WorkflowEmailTexts } from './WorkflowEmailTexts'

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
  const { reminders: r } = value
  const setSchedule = (patch: Partial<Reminders>) => onChange({ ...value, reminders: { ...r, ...patch } })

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
      <MessageCenterNote />
      <div className="grid gap-3 sm:grid-cols-3">
        {numberField('workflow-reminder-first', 'first_after_days', 365)}
        {numberField('workflow-reminder-repeat', 'repeat_days', 365)}
        {numberField('workflow-reminder-max', 'max', 10)}
      </div>

      <WorkflowEmailTexts token={token} idPrefix="workflow-reminder" title={t('reminders.email')} placeholders={REMINDER_PLACEHOLDERS} sampleKind="reminder"
        labels={{ insert: t('reminders.insert'), subject: t('reminders.subject'), text: t('reminders.text'), sample: t('reminders.sample') }}
        value={{ subjects: value.subjects, texts: value.texts }} standard={standard}
        onChange={v => onChange({ ...value, subjects: v.subjects, texts: v.texts })} />
    </section>
  )
}
