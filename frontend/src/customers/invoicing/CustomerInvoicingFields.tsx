import { useTranslation } from 'react-i18next'
import { useAuth } from '../../auth/AuthContext'
import { useModules } from '../../modules/ModulesProvider'
import { WorkflowSelect } from '../../workflows/WorkflowSelect'
import type { CustomerInvoicing, DocumentLanguage } from '../types'

const LANGUAGES: { value: DocumentLanguage; key: 'shopLanguage' | 'english' | 'dutch' | 'portuguese' }[] = [
  { value: '', key: 'shopLanguage' },
  { value: 'en', key: 'english' },
  { value: 'nl', key: 'dutch' },
  { value: 'pt-BR', key: 'portuguese' },
]

const labelClass = 'block text-2xs font-medium text-ink-4 caps-label mb-1.5'
const inputClass = 'w-full px-3 py-2 text-xs rounded-lg bg-raised border border-line text-ink-2 placeholder-ink-4 outline-none focus:ring-1 focus:ring-focus transition-shadow'

// The invoice workflow the customer's invoices follow (Invoices only).
function WorkflowField({ value, onChange }: { value: string | null; onChange: (id: string | null) => void }) {
  const { t } = useTranslation('workflows')
  const { token } = useAuth()
  return (
    <div>
      <label htmlFor="invoicing-workflow" className={labelClass}>{t('picker.label')}</label>
      <WorkflowSelect token={token ?? ''} id="invoicing-workflow" value={value} onChange={onChange} className={inputClass} />
    </div>
  )
}

// How a customer is invoiced: who it is for, where reminders go, their
// bank account, payment term and document language. Empty fields use the
// shop's defaults, which the placeholders say.
export function CustomerInvoicingFields({ value, onChange }: { value: CustomerInvoicing; onChange: (v: CustomerInvoicing) => void }) {
  const { t } = useTranslation('customers')
  const { isOn } = useModules()
  const set = <K extends keyof CustomerInvoicing>(key: K, v: CustomerInvoicing[K]) => onChange({ ...value, [key]: v })

  return (
    <fieldset className="rounded-xl border border-line p-4 space-y-3">
      <legend className="sr-only">{t('edit.invoicing.title')}</legend>
      <h3 aria-hidden="true" className="text-xs font-semibold text-ink">{t('edit.invoicing.title')}</h3>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div>
          <label htmlFor="invoicing-attention" className={labelClass}>{t('edit.invoicing.attention')}</label>
          <input id="invoicing-attention" type="text" value={value.attention} onChange={e => set('attention', e.target.value)} className={inputClass} />
        </div>
        <div>
          <label htmlFor="invoicing-reminder-email" className={labelClass}>{t('edit.invoicing.reminderEmail')}</label>
          <input
            id="invoicing-reminder-email" type="email" value={value.reminder_email}
            placeholder={t('edit.invoicing.sameAsBillingEmail')}
            onChange={e => set('reminder_email', e.target.value)} className={inputClass}
          />
        </div>
        <div>
          <label htmlFor="invoicing-iban" className={labelClass}>{t('edit.invoicing.iban')}</label>
          <input id="invoicing-iban" type="text" value={value.iban} autoComplete="off" onChange={e => set('iban', e.target.value)} className={inputClass} />
        </div>
        <div>
          <label htmlFor="invoicing-term" className={labelClass}>{t('edit.invoicing.paymentTerm')}</label>
          <input
            id="invoicing-term" type="number" inputMode="numeric" min={0} max={365}
            value={value.payment_term_days ?? ''} placeholder={t('edit.invoicing.shopDefault')}
            onChange={e => set('payment_term_days', e.target.value === '' ? null : Number(e.target.value))}
            className={inputClass}
          />
        </div>
        <div>
          <label htmlFor="invoicing-language" className={labelClass}>{t('edit.invoicing.language')}</label>
          <select
            id="invoicing-language" value={value.language}
            onChange={e => set('language', e.target.value as DocumentLanguage)} className={inputClass}
          >
            {LANGUAGES.map(l => <option key={l.key} value={l.value}>{t(`edit.invoicing.languages.${l.key}`)}</option>)}
          </select>
        </div>
        {isOn('invoices') && <WorkflowField value={value.workflow_id ?? null} onChange={v => set('workflow_id', v)} />}
      </div>
    </fieldset>
  )
}
