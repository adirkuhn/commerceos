import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { primary, secondary } from '../../bank/ui'
import { useConfirm } from '../../components/common/useConfirm'
import { EntityLink } from '../../entities/EntityLink'
import { useMoneyFormat } from '../../format/amountVisibility'
import { applyInvoiceTotals, checkInvoiceTotals, MAX_TOTALS_APPLY } from '../../mbimport/api'
import type { InvoiceTotalCase } from '../../mbimport/types'
import { TypedTotalDialog } from './TypedTotalDialog'

const TYPEABLE = new Set(['not_connected', 'not_found', 'check_by_hand'])

// Sales invoices imported from Moneybird before #301 took a unit price
// rounded to the cent. Check reads every one in Moneybird again, a page at
// a time, and lists those whose total, net or VAT differs (nothing
// changes); Correct puts them right in place after the shop confirms. A
// closed year or filed VAT period is listed only; without Moneybird the
// shop types the PDF's total. Owner and admin only.
export function ImportedInvoiceTotalsPanel({ token }: { token: string }) {
  const { t } = useTranslation('settings')
  const money = useMoneyFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [cases, setCases] = useState<InvoiceTotalCase[] | null>(null)
  const [checked, setChecked] = useState({ checked: 0, total: 0 })
  const [connected, setConnected] = useState(true)
  const [applied, setApplied] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [typing, setTyping] = useState<InvoiceTotalCase | null>(null)

  const todo = (cases ?? []).filter(c => c.status === 'correct' && !c.applied)

  async function work(run: () => Promise<void>) {
    setBusy(true)
    setError('')
    try {
      await run()
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.importTotals.failed'))
    } finally {
      setBusy(false)
    }
  }

  const check = () => work(async () => {
    setApplied(null)
    setCases(null)
    const found: InvoiceTotalCase[] = []
    let cursor = ''
    let seen = 0
    do {
      const page = await checkInvoiceTotals(token, cursor)
      seen += page.checked
      found.push(...page.cases)
      setChecked({ checked: seen, total: page.total })
      setConnected(page.connected)
      cursor = page.next_cursor
    } while (cursor)
    setCases(found)
  })

  function replace(updated: InvoiceTotalCase[]) {
    const byId = new Map(updated.map(c => [c.invoice_id, c]))
    setCases(prev => (prev ?? []).map(c => byId.get(c.invoice_id) ?? c))
  }

  async function correct() {
    const ok = await confirm({
      title: t('bookkeeping.importTotals.confirmTitle', { count: todo.length }),
      message: t('bookkeeping.importTotals.confirmMessage'),
      confirmLabel: t('bookkeeping.importTotals.correct', { count: todo.length }),
    })
    if (!ok) return
    await work(async () => {
      const ids = todo.map(c => c.invoice_id)
      let done = 0
      for (let i = 0; i < ids.length; i += MAX_TOTALS_APPLY) {
        const res = await applyInvoiceTotals(token, ids.slice(i, i + MAX_TOTALS_APPLY))
        replace(res.cases)
        done += res.cases.filter(c => c.applied).length
      }
      setApplied(done)
    })
  }

  function what(c: InvoiceTotalCase) {
    if (c.error) return <span className="text-danger">{c.error}</span>
    if (c.applied) return t('bookkeeping.importTotals.corrected', { amount: money(c.right_gross_minor ?? 0, c.currency) })
    const text = t(`bookkeeping.importTotals.status.${c.status}`)
    if (!TYPEABLE.has(c.status)) return <span className={c.status === 'filed' ? 'text-warning' : ''}>{text}</span>
    return (
      <span className="flex items-center gap-2">
        <span className="text-ink-4">{text}</span>
        <button type="button" className="text-accent hover:underline" onClick={() => setTyping(c)}>{t('bookkeeping.importTotals.type')}</button>
      </span>
    )
  }

  const amount = (minor: number | null, c: InvoiceTotalCase) => (minor === null ? '–' : money(minor, c.currency))
  const known = (c: InvoiceTotalCase, minor: number) => (c.right_gross_minor === null ? '–' : money(minor, c.currency))
  const th = 'px-2 py-1.5 font-medium'

  return (
    <section aria-labelledby="bk-import-totals-title" className="space-y-3" data-testid="imported-invoice-totals">
      <h3 id="bk-import-totals-title" className="text-base font-semibold text-ink">{t('bookkeeping.importTotals.title')}</h3>
      <p className="text-xs text-ink-3">{t('bookkeeping.importTotals.hint')}</p>
      <div className="flex gap-2">
        <button type="button" className={secondary} disabled={busy} onClick={check}>{t('bookkeeping.importTotals.check')}</button>
        {todo.length > 0 && (
          <button type="button" className={primary} disabled={busy} onClick={correct}>
            {t('bookkeeping.importTotals.correct', { count: todo.length })}
          </button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {busy && cases === null && checked.total > 0 && (
        <p className="text-xs text-ink-4">{t('bookkeeping.importTotals.checking', checked)}</p>
      )}
      {cases && (
        <p role="status" className="text-xs text-ink-3">
          {applied !== null ? t('bookkeeping.importTotals.applied', { count: applied })
            : cases.length === 0 ? t('bookkeeping.importTotals.none', { checked: checked.checked })
              : t('bookkeeping.importTotals.found', { count: cases.length, checked: checked.checked })}
        </p>
      )}
      {cases && !connected && <p className="text-xs text-warning">{t('bookkeeping.importTotals.notConnected')}</p>}
      {cases && cases.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line">
          <table className="w-full text-xs">
            <thead className="bg-sunken text-ink-4">
              <tr>
                <th className={`${th} text-left`}>{t('bookkeeping.importTotals.invoice')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.here')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.right')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.difference')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.netDifference')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.vatDifference')}</th>
                <th className={`${th} text-right`}>{t('bookkeeping.importTotals.paid')}</th>
                <th className={`${th} text-left`}>{t('bookkeeping.importTotals.what')}</th>
              </tr>
            </thead>
            <tbody>
              {cases.map(c => (
                <tr key={c.invoice_id} className="border-t border-line">
                  <td className="px-2 py-1.5">
                    <EntityLink type="invoice" id={c.invoice_id} className="text-accent hover:underline">{c.number}</EntityLink>
                  </td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(c.before_gross_minor, c.currency)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{amount(c.right_gross_minor, c)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{known(c, c.difference_minor)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{known(c, c.net_difference_minor)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{known(c, c.vat_difference_minor)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">
                    {money(c.paid_minor, c.currency)}
                    {c.state && <span className="block text-2xs text-ink-4">{t(`bookkeeping.importTotals.paidState.${c.state}`)}</span>}
                  </td>
                  <td className="px-2 py-1.5">{what(c)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {typing && (
        <TypedTotalDialog token={token} invoice={typing} onClose={() => setTyping(null)}
          onDone={c => { replace([c]); setTyping(null) }} />
      )}
      {confirmDialog}
    </section>
  )
}
