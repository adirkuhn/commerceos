import { useTranslation } from 'react-i18next'
import { FormCard } from '../../../pms/FormCard'
import { Field, INPUT, LABEL, Segmented } from './fields'
import type { CourierDraft } from '../courierForm'
import type { CourierKind } from '../../courierTypes'

interface Props {
  draft: CourierDraft
  set: <K extends keyof CourierDraft>(key: K, value: CourierDraft[K]) => void
  disabled: boolean
}

// Who the courier is and how to reach them.
export function ContactCard({ draft, set, disabled }: Props) {
  const { t } = useTranslation('deliveries')
  return (
    <FormCard title={t('couriers.form.contactTitle')} description={t('couriers.form.contactText')}>
      <div>
        <span className={LABEL}>{t('couriers.form.kind')}</span>
        <Segmented<CourierKind> label={t('couriers.form.kind')} value={draft.kind} onChange={v => set('kind', v)} disabled={disabled}
          options={[{ value: 'person', label: t('couriers.person') }, { value: 'company', label: t('couriers.company') }]} />
      </div>
      <Field label={draft.kind === 'company' ? t('couriers.form.companyName') : t('couriers.form.name')}>
        {id => <input id={id} className={INPUT} value={draft.name} onChange={e => set('name', e.target.value)} disabled={disabled} required maxLength={200} />}
      </Field>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('couriers.form.email')}>
          {id => <input id={id} type="email" className={INPUT} value={draft.email} onChange={e => set('email', e.target.value)} disabled={disabled} maxLength={200} />}
        </Field>
        <Field label={t('couriers.form.phone')}>
          {id => <input id={id} type="tel" className={INPUT} value={draft.phone} onChange={e => set('phone', e.target.value)} disabled={disabled} maxLength={50} />}
        </Field>
      </div>
    </FormCard>
  )
}
