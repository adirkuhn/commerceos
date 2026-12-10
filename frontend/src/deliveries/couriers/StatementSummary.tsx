import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Money } from '../../format/amountVisibility'
import type { Totals } from '../courierTypes'

interface Props {
  deliveries: number
  needsKm: number
  unpaid: Totals
  selected: Totals | null
  selectedCount: number
  currency: string
  // The "Mark N paid" button, when the user may pay the selection.
  payAction?: ReactNode
}

// The period at a glance: how many deliveries, how many still need km,
// what is still to pay and what the ticked deliveries come to.
export function StatementSummary({ deliveries, needsKm, unpaid, selected, selectedCount, currency, payAction }: Props) {
  const { t } = useTranslation('deliveries')
  return (
    <div className="grid gap-3 grid-cols-2 lg:grid-cols-4">
      <Stat label={t('couriers.statement.deliveries')}><span className="text-2xl font-semibold text-ink tabular-nums">{deliveries}</span></Stat>
      <Stat label={t('couriers.statement.needsKm')} tone={needsKm > 0 ? 'warning' : undefined}>
        <span className={clsx('text-2xl font-semibold tabular-nums', needsKm > 0 ? 'text-warning' : 'text-ink')}>{needsKm}</span>
        {needsKm > 0 && <p className="mt-1 text-2xs text-ink-4">{t('couriers.statement.needsKmNote', { count: needsKm })}</p>}
      </Stat>
      <Stat label={t('couriers.statement.unpaidTotal')}><TotalsValue totals={unpaid} currency={currency} /></Stat>
      {selected && selectedCount > 0 && (
        <Stat label={t('couriers.statement.selectedTotal')} tone="accent">
          <TotalsValue totals={selected} currency={currency} />
          {payAction && <div className="mt-2">{payAction}</div>}
        </Stat>
      )}
    </div>
  )
}

function Stat({ label, tone, children }: { label: string; tone?: 'warning' | 'accent'; children: ReactNode }) {
  return (
    <section aria-label={label} className={clsx('rounded-xl border bg-raised px-4 py-3',
      tone === 'warning' ? 'border-warning/40' : tone === 'accent' ? 'border-accent/50' : 'border-line')}>
      <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-1">{label}</h3>
      {children}
    </section>
  )
}

function TotalsValue({ totals, currency }: { totals: Totals; currency: string }) {
  const { t } = useTranslation('deliveries')
  return (
    <>
      <Money minor={totals.total_minor} currency={currency} className="text-2xl font-semibold text-ink" />
      <dl className="mt-1 flex gap-3 text-2xs text-ink-4">
        <div className="flex gap-1"><dt>{t('couriers.statement.subtotal')}</dt><dd className="tabular-nums"><Money minor={totals.subtotal_minor} currency={currency} /></dd></div>
        <div className="flex gap-1"><dt>{t('couriers.statement.vat')}</dt><dd className="tabular-nums"><Money minor={totals.vat_minor} currency={currency} /></dd></div>
      </dl>
    </>
  )
}
