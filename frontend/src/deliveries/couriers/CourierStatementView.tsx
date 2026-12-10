import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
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
import { HEADER_BUTTON, HEADER_PRIMARY, PageHeader } from '../../components/common/PageHeader'
import { PeriodBar } from './PeriodBar'
import { StatementSummary } from './StatementSummary'
import { useCourierPayouts, useCourierStatement } from './useCouriers'
import { StatementTable } from './StatementTable'
import { PayDialog } from './PayDialog'
import { PayoutList } from './PayoutList'
import type { Payout } from '../courierTypes'

// One courier's deliveries in a period (?from=&to=, this month by default)
// with what is owed for them: type the km, tick deliveries, mark them paid
// against the courier's invoice; print or export it as CSV.
export function CourierStatementView({ token, courierId, canEdit }: { token: string; courierId: string; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { today } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const month = monthOf(today())
  const [fromParam] = useQueryString('from')
  const [toParam] = useQueryString('to')
  const [, setSearchParams] = useSearchParams()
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

  // Both ends in one URL write: two setters would each start from the same
  // URL and the second would undo the first.
  function setPeriod(p: { from: string; to: string }) {
    setSearchParams(prev => {
      const next = new URLSearchParams(prev)
      next.set('from', p.from)
      next.set('to', p.to)
      return next
    }, { replace: true })
    setSelected(new Set())
  }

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
    <div className="flex flex-col h-full">
      <PageHeader
        back={{ to: '/couriers', label: t('couriers.title') }}
        title={s?.courier.name ?? ''}
        subtitle={s && `${t('couriers.statement.title')} · ${rateText(s.courier.default_rate, m => money(m, currency), 'km')}`}
        actions={<>
          <button type="button" className={HEADER_BUTTON} onClick={() => window.print()}><Printer size={13} /> {t('couriers.statement.print')}</button>
          <button type="button" className={HEADER_BUTTON} onClick={exportCsv} disabled={!s}><Download size={13} /> {t('couriers.statement.csv')}</button>
          <Link to={`/couriers/${encodeURIComponent(courierId)}/edit`} className={HEADER_BUTTON}><Pencil size={13} /> {t('couriers.statement.edit')}</Link>
        </>}
      />

      <div className="flex-1 overflow-y-auto">
        <div className="max-w-6xl mx-auto p-6 space-y-4">
          <PeriodBar from={from} to={to} today={today()} onChange={setPeriod} />

          {(statement.error || error) && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{statement.error || error}</p>}
          {notice && <p role="status" className="text-xs text-success bg-success/10 rounded-lg px-3 py-2">{notice}</p>}

          {s && (
            <StatementSummary
              deliveries={s.lines.length} needsKm={s.needs_km} unpaid={s.unpaid} currency={currency}
              selected={chosen} selectedCount={selected.size}
              payAction={canEdit && (
                <button type="button" onClick={() => setPaying(true)} className={`${HEADER_PRIMARY} print:hidden`}>
                  {t('couriers.statement.markPaid', { count: selected.size })}
                </button>
              )}
            />
          )}

          {s && (
            <section className="rounded-xl border border-line bg-raised overflow-hidden">
              <h2 className="px-4 py-3 border-b border-line caps-label-widest text-2xs font-bold text-ink">{t('couriers.statement.linesTitle')}</h2>
              {s.lines.length === 0
                ? <p className="px-4 py-8 text-center text-xs text-ink-4">{t('couriers.statement.empty')}</p>
                : <div className="overflow-x-auto"><StatementTable lines={s.lines} currency={currency} selected={selected} onSelect={setSelected} onKm={saveKm} /></div>}
            </section>
          )}

          <PayoutList payouts={payouts.data} canEdit={canEdit} onVoid={voidPayout} />
        </div>
      </div>
      {paying && s && chosen && (
        <PayDialog count={selected.size} courier={s.courier.name} total={money(chosen.total_minor, currency)} onPay={pay} onClose={() => setPaying(false)} />
      )}
      {confirmDialog}
    </div>
  )
}
