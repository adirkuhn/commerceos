import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Download, Pencil, Printer } from 'lucide-react'
import * as api from '../courierApi'
import { useMoneyFormat } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useQueryString } from '../../routing/useQueryState'
import { useConfirm } from '../../components/common/useConfirm'
import { downloadBlob } from '../../newsletter/download'
import { apiErrorText } from '../../api/apiErrorText'
import { rateText, selectedTotals, statementCsv } from '../statement'
import { monthOf } from './period'
import { useCourierPayouts, useCourierStatement } from './useCouriers'
import { StatementTable } from './StatementTable'
import { PayDialog } from './PayDialog'
import { PayoutList } from './PayoutList'
import type { Payout, Totals } from '../courierTypes'

const BUTTON = 'flex items-center gap-1.5 h-8 px-3 rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink'

// One courier's deliveries in a period (?from=&to=, this month by default)
// with what is owed for them: type the km, tick deliveries, mark them paid
// against the courier's invoice; print or export it as CSV.
export function CourierStatementView({ token, courierId, canEdit }: { token: string; courierId: string; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { today } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const month = monthOf(today())
  const [fromParam, setFrom] = useQueryString('from')
  const [toParam, setTo] = useQueryString('to')
  const from = fromParam || month.from
  const to = toParam || month.to
  const statement = useCourierStatement(token, courierId, from, to)
  const payouts = useCourierPayouts(token, courierId)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [paying, setPaying] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')

  const s = statement.data
  const currency = s?.courier.currency_code ?? ''
  const chosen = s ? selectedTotals(s.lines, selected, s.courier.vat_rate_basis_points) : null

  async function saveKm(salesOrderId: string, km: number | null) {
    await api.setDeliveryDistance(token, salesOrderId, km)
    statement.refresh()
  }

  async function pay(invoiceReference: string, note: string) {
    await api.payCourier(token, { courier_id: courierId, from, to, sales_order_ids: [...selected], invoice_reference: invoiceReference, note })
    setPaying(false)
    setSelected(new Set())
    setNotice(t('couriers.pay.done'))
    statement.refresh()
    payouts.refresh()
  }

  async function voidPayout(p: Payout) {
    if (!await confirm({ title: t('couriers.payouts.voidConfirm'), confirmLabel: t('couriers.payouts.void'), destructive: true })) return
    try {
      await api.voidPayout(token, p.id)
      statement.refresh()
      payouts.refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('couriers.payouts.voidFailed'))
    }
  }

  function exportCsv() {
    if (!s) return
    const col = (c: 'day' | 'order' | 'recipient' | 'city' | 'method' | 'km' | 'amount' | 'status') => t(`couriers.statement.col.${c}`)
    const header = [col('day'), col('order'), col('recipient'), col('city'), col('method'), col('km'),
      t('couriers.form.fixed'), t('couriers.form.perKm'), col('amount'), col('status')]
    const csv = statementCsv(s.lines, { header, paid: t('couriers.statement.paid'), unpaid: t('couriers.statement.unpaid'), needsKm: t('couriers.statement.needsKm') })
    downloadBlob(new Blob([csv], { type: 'text/csv' }), `${s.courier.name}-${from}-${to}.csv`)
  }

  return (
    <div className="p-5 space-y-4">
      <header className="flex flex-wrap items-end gap-3">
        <div className="flex-1 min-w-0">
          <h2 className="text-base font-semibold text-ink">{s?.courier.name ?? ''}</h2>
          {s && <p className="text-xs text-ink-4">{t('couriers.statement.title')} · {rateText(s.courier.default_rate, m => money(m, currency), 'km')}</p>}
        </div>
        <label className="text-xs print:hidden"><span className="block text-2xs font-semibold text-ink-3">{t('couriers.statement.from')}</span>
          <input type="date" value={from} onChange={e => { if (e.target.value) { setFrom(e.target.value); setSelected(new Set()) } }} className="h-8 px-2 rounded-md bg-surface border border-line" /></label>
        <label className="text-xs print:hidden"><span className="block text-2xs font-semibold text-ink-3">{t('couriers.statement.to')}</span>
          <input type="date" value={to} onChange={e => { if (e.target.value) { setTo(e.target.value); setSelected(new Set()) } }} className="h-8 px-2 rounded-md bg-surface border border-line" /></label>
        <div className="flex gap-2 print:hidden">
          <button type="button" className={BUTTON} onClick={() => window.print()}><Printer size={13} /> {t('couriers.statement.print')}</button>
          <button type="button" className={BUTTON} onClick={exportCsv} disabled={!s}><Download size={13} /> {t('couriers.statement.csv')}</button>
          <Link to={`/couriers/${encodeURIComponent(courierId)}/edit`} className={BUTTON}><Pencil size={13} /> {t('couriers.statement.edit')}</Link>
        </div>
      </header>

      {(statement.error || error) && <p role="alert" className="text-xs text-danger">{statement.error || error}</p>}
      {notice && <p role="status" className="text-xs text-success">{notice}</p>}
      {s && s.lines.length === 0 && <p className="text-xs text-ink-4">{t('couriers.statement.empty')}</p>}
      {s && s.needs_km > 0 && <p className="text-xs text-warning">{t('couriers.statement.needsKmNote', { count: s.needs_km })}</p>}

      {s && s.lines.length > 0 && (
        <div className="rounded-lg border border-line bg-raised overflow-x-auto">
          <StatementTable lines={s.lines} currency={currency} selected={selected} onSelect={setSelected} onKm={saveKm} />
        </div>
      )}

      {s && (
        <div className="flex flex-wrap gap-6 text-xs">
          <TotalsBlock label={t('couriers.statement.unpaidTotal')} totals={s.unpaid} currency={currency} />
          {chosen && selected.size > 0 && <TotalsBlock label={t('couriers.statement.selectedTotal')} totals={chosen} currency={currency} />}
          {canEdit && selected.size > 0 && (
            <button type="button" onClick={() => setPaying(true)} className="self-end h-8 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white print:hidden">
              {t('couriers.statement.markPaid', { count: selected.size })}
            </button>
          )}
        </div>
      )}

      <PayoutList payouts={payouts.data} canEdit={canEdit} onVoid={voidPayout} />
      {paying && s && chosen && (
        <PayDialog count={selected.size} courier={s.courier.name} total={money(chosen.total_minor, currency)} onPay={pay} onClose={() => setPaying(false)} />
      )}
      {confirmDialog}
    </div>
  )
}

function TotalsBlock({ label, totals, currency }: { label: string; totals: Totals; currency: string }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  return (
    <dl className="space-y-0.5" aria-label={label}>
      <dt className="caps-label-widest text-2xs font-bold text-ink">{label}</dt>
      <dd className="flex justify-between gap-6 text-ink-3"><span>{t('couriers.statement.subtotal')}</span><span className="tabular-nums">{money(totals.subtotal_minor, currency)}</span></dd>
      <dd className="flex justify-between gap-6 text-ink-3"><span>{t('couriers.statement.vat')}</span><span className="tabular-nums">{money(totals.vat_minor, currency)}</span></dd>
      <dd className="flex justify-between gap-6 font-semibold text-ink"><span>{t('couriers.statement.total')}</span><span className="tabular-nums">{money(totals.total_minor, currency)}</span></dd>
    </dl>
  )
}
