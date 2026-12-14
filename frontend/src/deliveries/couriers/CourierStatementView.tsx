import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { Download, Pencil, Printer } from 'lucide-react'
import * as api from '../courierApi'
import { useMoneyFormat } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useQueryString } from '../../routing/useQueryState'
import { downloadBlob } from '../../newsletter/download'
import { rateText, selectedTotals, statementCsv } from '../statement'
import { monthOf } from './period'
import { HEADER_BUTTON, HEADER_PRIMARY, PageHeader } from '../../components/common/PageHeader'
import { PeriodBar } from './PeriodBar'
import { StatementSummary } from './StatementSummary'
import { useCourierPayouts, useCourierStatement } from './useCouriers'
import { StatementTable } from './StatementTable'
import { CreatePaymentDialog } from './CreatePaymentDialog'
import { MarkPaidDialog } from './MarkPaidDialog'
import { PayoutList } from './PayoutList'
import { payoutsPage } from '../payout'
import type { Payout } from '../courierTypes'

// One courier's deliveries in a period (?from=&to=, this month by default)
// with what is owed for them: type the km, tick deliveries and create a
// payment for them; print or export it as CSV. Below, the courier's
// payments (?payments= page), each with its own page; one still to pay is
// marked paid here or there. The statement and the payments load at once.
export function CourierStatementView({ token, courierId, canEdit }: { token: string; courierId: string; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { today } = useDateFormat()
  const month = monthOf(today())
  const [fromParam] = useQueryString('from')
  const [toParam] = useQueryString('to')
  const [pageParam, setPageParam] = useQueryString('payments')
  const page = payoutsPage(pageParam ?? '')
  const [, setSearchParams] = useSearchParams()
  const from = fromParam || month.from
  const to = toParam || month.to
  const statement = useCourierStatement(token, courierId, from, to)
  const payouts = useCourierPayouts(token, courierId, page)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [paying, setPaying] = useState(false)
  const [markingPaid, setMarkingPaid] = useState<Payout | null>(null)
  const [notice, setNotice] = useState('')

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

  async function createPayment(note: string) {
    await api.createPayout(token, { courier_id: courierId, from, to, sales_order_ids: [...selected], note })
    setPaying(false)
    setSelected(new Set())
    setNotice(t('couriers.pay.done'))
    statement.refresh()
    if (page === 1) payouts.refresh()
    else setPageParam('')
  }

  function exportCsv() {
    if (!s) return
    const col = (c: 'day' | 'order' | 'recipient' | 'city' | 'method' | 'km' | 'amount' | 'status') => t(`couriers.statement.col.${c}`)
    const header = [col('day'), col('order'), col('recipient'), col('city'), col('method'), col('km'),
      t('couriers.form.fixed'), t('couriers.form.perKm'), col('amount'), col('status')]
    const csv = statementCsv(s.lines, { header, paid: t('couriers.statement.onPayment'), unpaid: t('couriers.statement.unpaid'), needsKm: t('couriers.statement.needsKm') })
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

          {(statement.error || payouts.error) && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{statement.error || payouts.error}</p>}
          {notice && <p role="status" className="text-xs text-success bg-success/10 rounded-lg px-3 py-2">{notice}</p>}

          {s && (
            <StatementSummary
              deliveries={s.lines.length} needsKm={s.needs_km} unpaid={s.unpaid} currency={currency}
              selected={chosen} selectedCount={selected.size}
              payAction={canEdit && (
                <button type="button" onClick={() => setPaying(true)} className={`${HEADER_PRIMARY} print:hidden`}>
                  {t('couriers.statement.createPayment', { count: selected.size })}
                </button>
              )}
            />
          )}

          {s && (
            <section className="rounded-xl border border-line bg-raised overflow-hidden">
              <h2 className="px-4 py-3 border-b border-line caps-label-widest text-2xs font-bold text-ink">{t('couriers.statement.linesTitle')}</h2>
              {s.lines.length === 0
                ? <p className="px-4 py-8 text-center text-xs text-ink-4">{t('couriers.statement.empty')}</p>
                : <div className="overflow-x-auto"><StatementTable courierId={courierId} lines={s.lines} currency={currency} selected={selected} onSelect={setSelected} onKm={saveKm} /></div>}
            </section>
          )}

          <PayoutList courierId={courierId} payouts={payouts.data.items} total={payouts.data.total} page={page}
            onPage={n => setPageParam(n > 1 ? String(n) : '')} canEdit={canEdit} onMarkPaid={setMarkingPaid} />
        </div>
      </div>
      {paying && s && chosen && (
        <CreatePaymentDialog count={selected.size} courier={s.courier.name} total={money(chosen.total_minor, currency)}
          onCreate={createPayment} onClose={() => setPaying(false)} />
      )}
      {markingPaid && (
        <MarkPaidDialog token={token} payout={markingPaid} today={today()} onClose={() => setMarkingPaid(null)}
          onDone={message => { setMarkingPaid(null); setNotice(message); payouts.refresh() }} />
      )}
    </div>
  )
}
