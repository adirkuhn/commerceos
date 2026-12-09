import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { FormCard } from '../../../pms/FormCard'
// Plain, not privacy-masked: the amounts are typed right above it.
import { formatMoney } from '../../../format/money'
import { currencyOptions } from '../../../settings/currencyOptions'
import { EXAMPLE_KM, examplePayMinor, vatMinor, type CourierDraft } from '../courierForm'
import { Field, INPUT, LABEL, MoneyInput } from './fields'

interface Props {
  draft: CourierDraft
  set: <K extends keyof CourierDraft>(key: K, value: CourierDraft[K]) => void
  // The shop's purchase VAT rates in %, offered as quick choices.
  vatRates: number[]
  disabled: boolean
}

// What the courier is paid: currency, VAT on their pay and the default
// rate, with what one delivery comes to.
export function PayCard({ draft, set, vatRates, disabled }: Props) {
  const { t } = useTranslation('deliveries')
  const currencies = currencyOptions()
  if (draft.currency_code && !currencies.some(c => c.value === draft.currency_code)) currencies.push({ value: draft.currency_code, label: draft.currency_code })
  const choices = [...new Set([0, ...vatRates])].sort((a, b) => a - b)
  const example = examplePayMinor(draft.fixed, draft.perKm, EXAMPLE_KM)

  return (
    <FormCard title={t('couriers.form.payTitle')} description={t('couriers.form.payText')}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('couriers.form.currency')}>
          {id => (
            <select id={id} className={INPUT} value={draft.currency_code} onChange={e => set('currency_code', e.target.value)} disabled={disabled} required>
              {currencies.map(c => <option key={c.value} value={c.value}>{c.label}</option>)}
            </select>
          )}
        </Field>
        <div>
          <span className={LABEL}>{t('couriers.form.vat')}</span>
          <div className="flex flex-wrap items-center gap-1.5">
            {choices.map(pct => (
              <button key={pct} type="button" aria-pressed={Number(draft.vat.replace(',', '.')) === pct} disabled={disabled} onClick={() => set('vat', String(pct))}
                className={clsx('px-2.5 py-1.5 rounded-lg border text-xs font-medium tabular-nums disabled:opacity-60',
                  Number(draft.vat.replace(',', '.')) === pct ? 'border-accent bg-accent/10 text-ink' : 'border-line text-ink-3 hover:bg-hover')}>
                {pct}%
              </button>
            ))}
            <span className="flex items-center rounded-lg border border-line bg-surface w-20">
              <input aria-label={t('couriers.form.vat')} inputMode="decimal" value={draft.vat} onChange={e => set('vat', e.target.value)} disabled={disabled}
                className="min-w-0 flex-1 px-2 py-1.5 text-xs text-right tabular-nums bg-transparent text-ink outline-none" />
              <span className="pr-2 text-2xs text-ink-4">%</span>
            </span>
          </div>
          <p className="mt-1 text-2xs text-ink-4">{t('couriers.form.vatHint')}</p>
        </div>
      </div>

      <div className="pt-1">
        <span className={LABEL}>{t('couriers.form.defaultRate')}</span>
        <div className="grid gap-3 sm:grid-cols-2">
          <MoneyInput label={t('couriers.form.fixed')} value={draft.fixed} onChange={v => set('fixed', v)} currency={draft.currency_code} unit={t('couriers.form.perDelivery')} disabled={disabled} />
          <MoneyInput label={t('couriers.form.perKm')} value={draft.perKm} onChange={v => set('perKm', v)} currency={draft.currency_code} unit={t('couriers.form.perKmUnit')} disabled={disabled} />
        </div>
        <p className="mt-1 text-2xs text-ink-4">{t('couriers.form.defaultRateHint')}</p>
      </div>

      {example !== null && draft.currency_code.length === 3 && (
        <p className="rounded-lg bg-fill px-3 py-2 text-xs text-ink-2" data-testid="rate-example">
          {vatMinor(example, draft.vat) > 0
            ? t('couriers.form.example', {
              km: EXAMPLE_KM, amount: formatMoney(example, draft.currency_code), vat: formatMoney(vatMinor(example, draft.vat), draft.currency_code),
            })
            : t('couriers.form.exampleShort', { km: EXAMPLE_KM, amount: formatMoney(example, draft.currency_code) })}
        </p>
      )}
    </FormCard>
  )
}
