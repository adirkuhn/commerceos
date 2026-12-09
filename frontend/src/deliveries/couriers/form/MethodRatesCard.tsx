import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'
import { FormCard } from '../../../pms/FormCard'
// Plain, not privacy-masked: the amounts are typed right above it.
import { formatMoney } from '../../../format/money'
import { ShippingMethodSelect } from '../../../shipping/methods/ShippingMethodSelect'
import { methodTitle } from '../../../shipping/methods/shippingMethods'
import { EXAMPLE_KM, examplePayMinor, type CourierDraft, type RateDraft } from '../courierForm'
import { MoneyInput } from './fields'
import type { UsedShippingMethod } from '../../../oms/types'

interface Props {
  draft: CourierDraft
  set: <K extends keyof CourierDraft>(key: K, value: CourierDraft[K]) => void
  methods: UsedShippingMethod[]
  disabled: boolean
}

// A rate of its own for some shipping methods, picked by name; every other
// method gets the default rate.
export function MethodRatesCard({ draft, set, methods, disabled }: Props) {
  const { t } = useTranslation('deliveries')
  const setRate = (i: number, patch: Partial<RateDraft>) => set('rates', draft.rates.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  const add = (method: string) => set('rates', [...draft.rates, { shipping_method: method, fixed: draft.fixed, perKm: draft.perKm }])

  return (
    <FormCard title={t('couriers.form.methodRates')} description={t('couriers.form.methodRatesText')}>
      {draft.rates.length === 0 && <p className="text-xs text-ink-4">{t('couriers.form.noRates')}</p>}
      {draft.rates.length > 0 && (
        <ul className="divide-y divide-line rounded-lg border border-line">
          {draft.rates.map((r, i) => {
            const title = methodTitle(methods, r.shipping_method)
            const example = examplePayMinor(r.fixed, r.perKm, EXAMPLE_KM)
            return (
              <li key={r.shipping_method} className="p-3 space-y-2" data-testid="method-rate">
                <div className="flex items-start gap-2">
                  <div className="flex-1 min-w-0">
                    <p className="text-xs font-semibold text-ink truncate">{title}</p>
                    {title !== r.shipping_method && <p className="text-2xs font-mono text-ink-4 truncate">{r.shipping_method}</p>}
                  </div>
                  {!disabled && (
                    <button type="button" onClick={() => set('rates', draft.rates.filter((_, j) => j !== i))}
                      aria-label={t('couriers.form.removeRate', { method: title })} className="p-1 rounded text-ink-4 hover:text-ink hover:bg-hover"><X size={14} /></button>
                  )}
                </div>
                <div className="grid gap-2 sm:grid-cols-2">
                  <MoneyInput label={t('couriers.form.fixedFor', { method: title })} value={r.fixed} onChange={v => setRate(i, { fixed: v })}
                    currency={draft.currency_code} unit={t('couriers.form.perDelivery')} disabled={disabled} />
                  <MoneyInput label={t('couriers.form.perKmFor', { method: title })} value={r.perKm} onChange={v => setRate(i, { perKm: v })}
                    currency={draft.currency_code} unit={t('couriers.form.perKmUnit')} disabled={disabled} />
                </div>
                {example !== null && draft.currency_code.length === 3 && (
                  <p className="text-2xs text-ink-4">{t('couriers.form.exampleShort', { km: EXAMPLE_KM, amount: formatMoney(example, draft.currency_code) })}</p>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <ShippingMethodSelect methods={methods} taken={draft.rates.map(r => r.shipping_method)} onPick={add} label={t('couriers.form.addRate')} disabled={disabled} />
    </FormCard>
  )
}
