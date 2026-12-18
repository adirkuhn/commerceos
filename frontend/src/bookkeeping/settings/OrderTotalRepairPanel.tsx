import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import { primary, secondary } from '../../bank/ui'
import { useConfirm } from '../../components/common/useConfirm'
import { useMoneyFormat } from '../../format/amountVisibility'
import { applyOrderTotalRepair, getOrderTotalRepair } from '../../invoices/api'
import type { OrderTotalRepair, OrderTotalRepairCase } from '../../invoices/types'

// Invoices made from an order before they copied its lines as charged
// worked the VAT out again and may come to a cent or two more or less
// than the order, or put a line under another VAT code than the order's. Check lists them and what the repair would do (nothing
// changes); Repair does it, after the shop confirms. Owner and admin only.
export function OrderTotalRepairPanel({ token }: { token: string }) {
  const { t } = useTranslation('settings')
  const money = useMoneyFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [report, setReport] = useState<OrderTotalRepair | null>(null)
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const todo = (report?.cases ?? []).filter(c => c.action !== '' && !c.applied)

  async function run(work: () => Promise<OrderTotalRepair>, applied: boolean) {
    setBusy(true)
    setError('')
    try {
      setReport(await work())
      setDone(applied)
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.orderRepair.failed'))
    } finally {
      setBusy(false)
    }
  }

  async function repair() {
    const reissued = todo.filter(c => c.action === 'credit_and_reissue').length
    const ok = await confirm({
      title: t('bookkeeping.orderRepair.confirmTitle', { count: todo.length }),
      message: [t('bookkeeping.orderRepair.confirmCorrect', { count: todo.length - reissued }),
        reissued > 0 ? t('bookkeeping.orderRepair.confirmReissue', { count: reissued }) : ''].filter(Boolean).join(' '),
      confirmLabel: t('bookkeeping.orderRepair.repair', { count: todo.length }),
    })
    if (ok) await run(() => applyOrderTotalRepair(token, todo.map(c => c.invoice_id)), true)
  }

  function what(c: OrderTotalRepairCase) {
    if (c.error) return <span className="text-danger">{c.error}</span>
    if (c.skip_reason) return <span className="text-ink-4">{t(`bookkeeping.orderRepair.skip.${c.skip_reason}`)}</span>
    if (c.action === '') return ''
    if (!c.applied) return t(`bookkeeping.orderRepair.action.${c.action}`)
    if (c.action === 'credit_and_reissue') {
      return t('bookkeeping.orderRepair.reissued', { credit: c.credit_note_number, invoice: c.new_invoice_number })
    }
    return t('bookkeeping.orderRepair.corrected', { amount: money(c.total_after_minor, c.currency) })
  }

  return (
    <section aria-labelledby="bk-order-repair-title" className="space-y-3" data-testid="order-total-repair">
      <h3 id="bk-order-repair-title" className="text-base font-semibold text-ink">{t('bookkeeping.orderRepair.title')}</h3>
      <p className="text-xs text-ink-3">{t('bookkeeping.orderRepair.hint')}</p>
      <div className="flex gap-2">
        <button type="button" className={secondary} disabled={busy} onClick={() => run(() => getOrderTotalRepair(token), false)}>
          {t('bookkeeping.orderRepair.check')}
        </button>
        {todo.length > 0 && (
          <button type="button" className={primary} disabled={busy} onClick={repair}>
            {t('bookkeeping.orderRepair.repair', { count: todo.length })}
          </button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {report && (
        <p role="status" className="text-xs text-ink-3">
          {done ? t('bookkeeping.orderRepair.applied', { count: report.cases.filter(c => c.applied).length })
            : t('bookkeeping.orderRepair.found', { count: report.cases.length, checked: report.checked })}
        </p>
      )}
      {report && report.cases.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line">
          <table className="w-full text-xs">
            <thead className="bg-sunken text-ink-4">
              <tr>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.orderRepair.invoice')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.orderRepair.order')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.orderRepair.orderTotal')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.orderRepair.invoiceTotal')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.orderRepair.paid')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.orderRepair.state')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.orderRepair.what')}</th>
              </tr>
            </thead>
            <tbody>
              {report.cases.map(c => (
                <tr key={c.invoice_id} className="border-t border-line">
                  <td className="px-2 py-1.5">
                    <Link to={`/invoices/${encodeURIComponent(c.invoice_id)}`} className="text-accent hover:underline">{c.invoice_number}</Link>
                  </td>
                  <td className="px-2 py-1.5">{c.order_number}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(c.order_total_minor, c.currency)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(c.invoice_total_minor, c.currency)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(c.paid_minor, c.currency)}</td>
                  <td className="px-2 py-1.5 text-ink-3">
                    {[c.reason === 'vat_code' ? t('bookkeeping.orderRepair.vatCode') : '', c.sent ? t('bookkeeping.orderRepair.sent') : '',
                      c.period_filed ? t('bookkeeping.orderRepair.filed') : ''].filter(Boolean).join(' · ')}
                  </td>
                  <td className="px-2 py-1.5">{what(c)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {confirmDialog}
    </section>
  )
}
