import { useState, type FormEvent } from 'react'
import clsx from 'clsx'
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { deletePayment, getInvoice, invoicePayment, recordPayment } from './api'
import { parseMinor } from './numbers'
import type { Invoice, PaymentRefund, Settlement } from './types'
import { EntityLink } from '../entities/EntityLink'
import { PaidViaBank, usePaidLinks } from '../bank/PaidViaBank'
import { PaidTwice } from '../bank/PaymentDuplicates'
import { showApiError } from '../components/common/errorToast'
import { LinkPaymentDialog } from '../bank/LinkPaymentDialog'
import { LinkPaymentButton } from '../bank/LinkPaymentButton'
import { MATCH_KIND } from '../bank/types'
import { getSalesOrderPaymentRemoval } from '../oms/api'

const label = 'block text-2xs font-medium text-ink-4 caps-label mb-1.5'
const input = 'w-full px-3 py-2 text-sm rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// What an issued invoice came to, what was credited and paid, and what is
// left; payments are recorded and removed here.
export function InvoicePayments({ token, invoice, settlement, onChange }: {
  token: string
  invoice: Invoice
  settlement: Settlement
  onChange: (inv: Invoice) => void
}) {
  const { t } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState('')
  const { balance_minor: balance } = settlement
  const money = (minor: number) => <Money minor={minor} currency={invoice.currency} />
  const viaBank = usePaidLinks(token, invoice.payments)
  const [linking, setLinking] = useState(false)
  // Its payment can be found among the bank's transactions while something
  // is open, or a payment typed in waits for its transaction.
  const linkable = invoice.status === 'issued' && invoice.credits_invoice_id === null &&
    (balance !== 0 || invoice.payments.some(p => p.bank_transaction_id === null))

  // An invoice issued with the paid text asks to be paid again once its
  // payment is gone: the shop is told before it goes.
  const saysPaid = async () => {
    if (invoice.status !== 'issued') return false
    try {
      return (await invoicePayment(token, invoice.id)).says_paid === true
    } catch {
      return false
    }
  }

  // A payment recorded from the invoice's order takes the order's payment
  // along (#282): the shop is told the order becomes unpaid too.
  const unpaysOrder = async (paymentId: string) => {
    if (!invoice.sales_order_id) return false
    try {
      const removal = await getSalesOrderPaymentRemoval(token, invoice.sales_order_id)
      return removal.allowed && removal.invoice_payment_ids.includes(paymentId)
    } catch {
      return false
    }
  }

  const onRemove = async (paymentId: string) => {
    const [paidText, orderToo] = await Promise.all([saysPaid(), unpaysOrder(paymentId)])
    const message = [t('payments.removeMessage'), paidText && t('payments.removeSaysPaid'), orderToo && t('payments.removeOrderUnpaid')]
      .filter(Boolean).join(' ')
    const ok = await confirm({ title: t('payments.removeTitle'), message, confirmLabel: t('payments.removeConfirm'), destructive: true })
    if (!ok) return
    setError('')
    try {
      onChange(await deletePayment(token, invoice.id, paymentId))
    } catch (e) {
      setError(apiErrorText(e) ?? t('payments.removeFailed'))
    }
  }

  return (
    <section aria-label={t('payments.title')} className="rounded-xl border border-line p-4 space-y-4">
      {confirmDialog}
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-xs font-semibold text-ink">{t('payments.title')}</h2>
        <div className="flex items-center gap-2">
          {linkable && (
            <LinkPaymentButton action="invoices.linkPayment" onClick={() => setLinking(true)}
              className="px-3 py-1.5 rounded-lg border border-line bg-raised text-ink-2 text-xs font-semibold hover:bg-hover" />
          )}
          {balance !== 0 && !adding && (
            <button type="button" onClick={() => setAdding(true)}
              className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover">
              {balance > 0 ? t('payments.record') : t('payments.recordRefund')}
            </button>
          )}
        </div>
      </div>
      {linking && (
        <LinkPaymentDialog token={token} kind={MATCH_KIND.invoice} documentId={invoice.id} onClose={() => setLinking(false)}
          onLinked={() => { setLinking(false); getInvoice(token, invoice.id).then(onChange).catch(showApiError) }} />
      )}

      <dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-1 text-sm max-w-xs">
        <dt className="text-ink-4">{t('payments.total')}</dt>
        <dd className="text-right tabular-nums text-ink-2">{money(invoice.totals.gross_minor)}</dd>
        {settlement.credited_minor !== 0 && (
          <><dt className="text-ink-4">{t('payments.credited')}</dt><dd className="text-right tabular-nums text-ink-2">{money(settlement.credited_minor)}</dd></>
        )}
        <dt className="text-ink-4">{t('payments.paid')}</dt>
        <dd className="text-right tabular-nums text-ink-2">{money(settlement.paid_minor)}</dd>
        <dt className="font-medium text-ink border-t border-line pt-1">
          {balance > 0 ? t('payments.balance') : balance < 0 ? t('payments.refund') : t('payments.settled')}
        </dt>
        <dd className={clsx('text-right tabular-nums font-semibold border-t border-line pt-1', settlement.state === 'overdue' ? 'text-danger' : 'text-ink')}>
          {money(Math.abs(balance))}
        </dd>
      </dl>

      {balance < 0 && (
        <PaidTwice token={token} kind="invoice" documentId={invoice.id} reload={invoice.payments}
          onMerged={() => { getInvoice(token, invoice.id).then(onChange).catch(showApiError) }} />
      )}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {adding && (
        <PaymentForm token={token} invoice={invoice} balance={balance}
          onSaved={inv => { setAdding(false); onChange(inv) }} onCancel={() => setAdding(false)} />
      )}

      {invoice.payments.length === 0
        ? <p className="text-xs text-ink-4">{t('payments.none')}</p>
        : (
          <ul className="divide-y divide-line/60 text-sm">
            {invoice.payments.map(p => (
              <li key={p.id} id={`payment-${p.id}`} className="flex items-center gap-3 py-2">
                <span className="text-ink-3 w-24 shrink-0">{formatDate(p.paid_on)}</span>
                <span className="flex-1 min-w-0 text-ink-2">
                  <span className="block truncate">{p.note} <PaidViaBank link={viaBank[p.id]} /></span>
                  {p.refund && <PaidBackRefund refund={p.refund} />}
                </span>
                <span className="tabular-nums text-ink">{money(p.amount_minor)}</span>
                <button type="button" onClick={() => onRemove(p.id)} aria-label={t('payments.remove', { date: formatDate(p.paid_on) })}
                  className="p-1 rounded text-ink-4 hover:text-danger hover:bg-danger/10">
                  <Trash2 size={13} />
                </button>
              </li>
            ))}
          </ul>
        )}

      {invoice.credit_notes.length > 0 && (
        <div>
          <h3 className="text-2xs font-medium caps-label text-ink-4 mb-1">{t('payments.creditNotes')}</h3>
          <ul className="text-sm space-y-1">
            {invoice.credit_notes.map(n => (
              <li key={n.id} className="flex items-center gap-3">
                <EntityLink type="invoice" id={n.id} className="font-mono text-accent hover:underline">{n.number}</EntityLink>
                <span className="text-ink-3">{formatDate(n.issue_date)}</span>
                <span className="ml-auto tabular-nums text-ink-2">{money(n.gross_minor)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

// The order refund a negative payment pays back (#295): the item, linked
// to the refund, and its order.
function PaidBackRefund({ refund }: { refund: PaymentRefund }) {
  const { t } = useTranslation('invoices')
  const item = refund.quantity > 1 ? `${refund.quantity} × ${refund.item_name}` : refund.item_name
  return (
    <span className="block text-2xs text-ink-4">
      <EntityLink type="refund" id={refund.id} className="text-accent hover:underline">{t('payments.refundOf', { item })}</EntityLink>
      {' · '}
      <EntityLink type="order" id={refund.sales_order_id} className="text-accent hover:underline">{t('payments.refundOrder', { number: refund.order_number })}</EntityLink>
    </span>
  )
}

function PaymentForm({ token, invoice, balance, onSaved, onCancel }: {
  token: string
  invoice: Invoice
  balance: number
  onSaved: (inv: Invoice) => void
  onCancel: () => void
}) {
  const { t } = useTranslation('invoices')
  const { today } = useDateFormat()
  const [paidOn, setPaidOn] = useState(today)
  const [amount, setAmount] = useState(() => (balance / 100).toFixed(2))
  const [note, setNote] = useState('')
  const [invalid, setInvalid] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const minor = parseMinor(amount)
    if (minor === null || minor === 0) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    setBusy(true)
    setError('')
    try {
      onSaved(await recordPayment(token, invoice.id, { paid_on: paidOn, amount_minor: minor, note: note.trim() }))
    } catch (err) {
      setError(apiErrorText(err) ?? t('payments.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-3 sm:grid-cols-3 rounded-lg bg-sunken p-3">
      <div>
        <label htmlFor="payment-date" className={label}>{t('payments.paidOn')}</label>
        <input id="payment-date" type="date" required max={today()} value={paidOn} onChange={e => setPaidOn(e.target.value)} className={input} />
      </div>
      <div>
        <label htmlFor="payment-amount" className={label}>{t('payments.amount')}</label>
        <input id="payment-amount" inputMode="decimal" value={amount} onChange={e => setAmount(e.target.value)}
          aria-invalid={invalid || undefined} aria-describedby="payment-amount-help" className={clsx(input, invalid && 'border-danger')} />
        <p id="payment-amount-help" className="mt-1 text-2xs text-ink-4">{t('payments.amountHelp')}</p>
      </div>
      <div>
        <label htmlFor="payment-note" className={label}>{t('payments.note')}</label>
        <input id="payment-note" maxLength={500} value={note} onChange={e => setNote(e.target.value)} className={input} />
      </div>
      {error && <p role="alert" className="sm:col-span-3 text-xs text-danger">{error}</p>}
      <div className="sm:col-span-3 flex justify-end gap-2">
        <button type="button" onClick={onCancel} className="px-3 py-1.5 rounded-lg text-xs font-semibold text-ink-3 hover:bg-hover">{t('payments.cancel')}</button>
        <button type="submit" disabled={busy}
          className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
          {busy ? t('payments.saving') : t('payments.save')}
        </button>
      </div>
    </form>
  )
}
