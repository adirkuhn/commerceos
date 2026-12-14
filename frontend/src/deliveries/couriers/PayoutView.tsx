import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Ban, CheckCircle2, Download, Printer } from 'lucide-react'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useConfirm } from '../../components/common/useConfirm'
import { HEADER_BUTTON, HEADER_PRIMARY, PageHeader } from '../../components/common/PageHeader'
import { downloadBlob } from '../../newsletter/download'
import { apiErrorText } from '../../api/apiErrorText'
import * as api from '../courierApi'
import { payoutCsv } from '../payout'
import { usePayout } from './useCouriers'
import { PayoutStatusBadge } from './PayoutList'
import { PayoutShipments } from './PayoutShipments'
import { PayoutFiles } from './PayoutFiles'
import { MarkPaidDialog } from './MarkPaidDialog'

interface PayoutViewProps {
  token: string
  courierId: string
  payoutId: string
  canEdit: boolean
}

// One courier payment, /couriers/:courierId/payouts/:payoutId: its status,
// period and totals, the shipments it pays (print or CSV), its proofs of
// payment; still to pay it can be marked paid, and it can be voided.
export function PayoutView({ token, courierId, payoutId, canEdit }: PayoutViewProps) {
  const { t } = useTranslation('deliveries')
  const { formatDate, formatDateTime, today } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const payout = usePayout(token, payoutId)
  const [markingPaid, setMarkingPaid] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const p = payout.data
  const editable = canEdit && p !== null && p.status !== 'voided'

  async function voidIt() {
    if (!await confirm({ title: t('couriers.payouts.voidConfirm'), confirmLabel: t('couriers.payouts.void'), destructive: true })) return
    setError('')
    try {
      await api.voidPayout(token, payoutId)
      payout.refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('couriers.payouts.voidFailed'))
    }
  }

  function exportCsv() {
    if (!p) return
    const col = (c: 'day' | 'order' | 'customer' | 'city' | 'method' | 'km' | 'amount') => t(`couriers.payout.col.${c}`)
    const header = [col('day'), col('order'), col('customer'), col('city'), col('method'), col('km'),
      t('couriers.form.fixed'), t('couriers.form.perKm'), col('amount')]
    downloadBlob(new Blob([payoutCsv(p.lines, header)], { type: 'text/csv' }), `${p.courier_name}-${p.period_from}-${p.period_to}.csv`)
  }

  const dash = t('couriers.payout.none')
  return (
    <div className="flex flex-col h-full">
      <PageHeader
        back={{ to: `/couriers/${encodeURIComponent(courierId)}`, label: p?.courier_name ?? '', entity: { type: 'courier', id: courierId } }}
        title={p ? t('couriers.payout.title', { date: formatDate(p.created_at) }) : ''}
        subtitle={p && <PayoutStatusBadge status={p.status} />}
        actions={p && <>
          <button type="button" className={HEADER_BUTTON} onClick={() => window.print()}><Printer size={13} /> {t('couriers.payout.print')}</button>
          <button type="button" className={HEADER_BUTTON} onClick={exportCsv}><Download size={13} /> {t('couriers.payout.csv')}</button>
          {editable && <button type="button" className={`${HEADER_BUTTON} text-danger`} onClick={voidIt}><Ban size={13} /> {t('couriers.payouts.void')}</button>}
          {editable && p.status === 'open' && (
            <button type="button" className={HEADER_PRIMARY} onClick={() => setMarkingPaid(true)}><CheckCircle2 size={13} /> {t('couriers.payouts.markPaid')}</button>
          )}
        </>}
      />

      <div className="flex-1 overflow-y-auto">
        <div className="max-w-6xl mx-auto p-6 space-y-4">
          {(payout.error || error) && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{payout.error || error}</p>}
          {notice && <p role="status" className="text-xs text-success bg-success/10 rounded-lg px-3 py-2">{notice}</p>}
          {p?.status === 'voided' && p.voided_at && (
            <p className="text-xs text-ink-3 bg-fill rounded-lg px-3 py-2">{t('couriers.payout.voided', { date: formatDateTime(p.voided_at) })}</p>
          )}

          {p && (
            <div className="grid gap-3 md:grid-cols-3">
              <section className="md:col-span-2 rounded-xl border border-line bg-raised px-4 py-3">
                <dl className="grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-3 text-xs">
                  <Fact label={t('couriers.payout.period')}>{t('couriers.payouts.period', { from: formatDate(p.period_from), to: formatDate(p.period_to) })}</Fact>
                  <Fact label={t('couriers.payout.created')}>{formatDateTime(p.created_at)}</Fact>
                  <Fact label={t('couriers.payout.paidOn')}>{p.paid_on ? formatDate(p.paid_on) : dash}</Fact>
                  <Fact label={t('couriers.payout.invoice')}>{p.invoice_reference || dash}</Fact>
                  <Fact label={t('couriers.payout.note')} wide>{p.note || dash}</Fact>
                </dl>
              </section>
              <section aria-label={t('couriers.payout.totals')} className="rounded-xl border border-line bg-raised px-4 py-3">
                <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-1">{t('couriers.payouts.count', { count: p.deliveries })}</h3>
                <Money minor={p.totals.total_minor} currency={p.currency_code} className="text-2xl font-semibold text-ink" />
                <dl className="mt-1 flex gap-3 text-2xs text-ink-4">
                  <div className="flex gap-1"><dt>{t('couriers.statement.subtotal')}</dt><dd className="tabular-nums"><Money minor={p.totals.subtotal_minor} currency={p.currency_code} /></dd></div>
                  <div className="flex gap-1"><dt>{t('couriers.statement.vat')}</dt><dd className="tabular-nums"><Money minor={p.totals.vat_minor} currency={p.currency_code} /></dd></div>
                </dl>
              </section>
            </div>
          )}

          {p && (
            <section className="rounded-xl border border-line bg-raised overflow-hidden">
              <h2 className="px-4 py-3 border-b border-line caps-label-widest text-2xs font-bold text-ink">{t('couriers.payout.shipmentsTitle')}</h2>
              <div className="overflow-x-auto"><PayoutShipments lines={p.lines} currency={p.currency_code} /></div>
            </section>
          )}

          {p && <PayoutFiles token={token} payoutId={p.id} files={p.files} canEdit={editable} onChange={payout.refresh} />}
        </div>
      </div>
      {markingPaid && p && (
        <MarkPaidDialog token={token} payout={p} today={today()} onClose={() => setMarkingPaid(false)}
          onDone={message => { setMarkingPaid(false); setNotice(message); payout.refresh() }} />
      )}
      {confirmDialog}
    </div>
  )
}

function Fact({ label, wide, children }: { label: string; wide?: boolean; children: ReactNode }) {
  return (
    <div className={wide ? 'col-span-2 sm:col-span-3' : undefined}>
      <dt className="caps-label-widest text-2xs font-bold text-ink-4">{label}</dt>
      <dd className="mt-0.5 text-ink-2 whitespace-pre-wrap">{children}</dd>
    </div>
  )
}
