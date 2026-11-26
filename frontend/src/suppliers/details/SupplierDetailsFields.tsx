import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { SupplierDetails } from '../types'

const labelClass = 'block text-2xs font-medium text-ink-4 caps-label mb-1.5'
const inputClass = 'w-full px-3 py-2 text-xs rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus transition-shadow'

type Key = keyof SupplierDetails

// A supplier's address, tax ids and bank account: what incoming invoices
// and payments need. All optional.
export function SupplierDetailsFields({ value, onChange }: { value: SupplierDetails; onChange: (v: SupplierDetails) => void }) {
  const { t } = useTranslation('suppliers')
  const field = (key: Key, label: string, opts: { autoComplete?: string; span?: boolean } = {}) => (
    <div className={opts.span ? 'sm:col-span-2' : undefined}>
      <label htmlFor={`supplier-${key}`} className={labelClass}>{label}</label>
      <input
        id={`supplier-${key}`} type="text" value={value[key]} autoComplete={opts.autoComplete ?? 'off'}
        onChange={e => onChange({ ...value, [key]: e.target.value })} className={inputClass}
      />
    </div>
  )
  return (
    <>
      <Group title={t('details.address')}>
        {field('address_1', t('details.address1'), { span: true })}
        {field('address_2', t('details.address2'), { span: true })}
        {field('postcode', t('details.postcode'))}
        {field('city', t('details.city'))}
      </Group>
      <Group title={t('details.taxAndBank')}>
        {field('vat_number', t('details.vatNumber'))}
        {field('kvk_number', t('details.kvkNumber'))}
        {field('iban', 'IBAN')}
        {field('bic', 'BIC')}
      </Group>
    </>
  )
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="rounded-xl border border-line p-4 space-y-3">
      <legend className="sr-only">{title}</legend>
      <h3 aria-hidden="true" className="text-xs font-semibold text-ink">{title}</h3>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">{children}</div>
    </fieldset>
  )
}
