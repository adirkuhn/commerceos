import { useState } from 'react'
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatMoney } from '../format/money'
import { parseMinor } from '../invoices/numbers'
import { deleteIncomingPayment, getIncoming, recordIncomingPayment } from './api'
import { kindSign, type IncomingDocument } from './types'
import { PaidViaBank, usePaidLinks } from '../bank/PaidViaBank'
import { OpenBatchNote } from '../bank/OpenBatchNote'
import { PaidTwice } from '../bank/PaymentDuplicates'
import { showApiError } from '../components/common/errorToast'
import { LinkPaymentDialog } from '../bank/LinkPaymentDialog'
import { LinkPaymentButton } from '../bank/LinkPaymentButton'
import { MATCH_KIND } from '../bank/types'

// What was paid for a booked purchase invoice or receipt, recorded by hand,
// and what is left. On a credit note it is the money the supplier paid
// back and what it still owes, shown and typed in positive; the API counts
// them as the books do, negative (kindSign).
export function IncomingPayments({ token, doc, onChange }: { token: string; doc: IncomingDocument; onChange: (d: IncomingDocument) => void }) {
  const { t } = useTranslation('incoming')
  const { formatDate, today } = useDateFormat()
  const viaBank = usePaidLinks(token, doc.payments)
  const [adding, setAdding] = useState(false)
  const [paidOn, setPaidOn] = useState(today)
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  const booked = doc.status === 'booked'
  const sign = kindSign(doc.kind)
  const credit = sign < 0
  const say = (key: 'record' | 'none' | 'date' | 'balance') => credit ? t(`payments.credit.${key}`) : t(`payments.${key}`)
  const [linking, setLinking] = useState(false)
  // Its payment can be found among the bank's transactions while something
  // is open, or a payment typed in waits for its transaction.
  const linkable = booked && doc.kind !== 'general' &&
    (doc.settlement.balance_minor !== 0 || doc.payments.some(p => p.bank_transaction_id === null))

  async function record() {
    const minor = parseMinor(amount)
    if (minor === null) { setError(t('lines.invalidNumber')); return }
    setError('')
    try {
      onChange(await recordIncomingPayment(token, doc.id, { paid_on: paidOn, amount_minor: sign * minor, note }))
      setAdding(false)
      setAmount('')
      setNote('')
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  async function remove(paymentId: string) {
    setError('')
    try {
      onChange(await deleteIncomingPayment(token, doc.id, paymentId))
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  const field = 'rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink'
  return (
    <section aria-label={t('payments.title')} className="space-y-2">
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold text-ink-2 caps-label">{t('payments.title')}</h2>
        <span className="flex items-center gap-3">
          {linkable && (
            <LinkPaymentButton action="incoming.linkPayment" onClick={() => setLinking(true)}
              className="text-xs text-accent hover:underline" />
          )}
          {booked && !adding && (
            <button type="button" onClick={() => { setAdding(true); setAmount((sign * doc.settlement.balance_minor / 100).toFixed(2)) }} className="text-xs text-accent hover:underline">
              {say('record')}
            </button>
          )}
        </span>
      </div>
      {linking && (
        <LinkPaymentDialog token={token} kind={MATCH_KIND.incoming} documentId={doc.id} onClose={() => setLinking(false)}
          onLinked={() => { setLinking(false); getIncoming(token, doc.id).then(onChange).catch(showApiError) }} />
      )}
      {!booked && <p className="text-2xs text-ink-4">{t('payments.bookFirst')}</p>}
      {booked && doc.payments.length === 0 && !adding && <p className="text-2xs text-ink-4">{say('none')}</p>}
      {booked && !credit && doc.settlement.balance_minor > 0 && <OpenBatchNote token={token} documentId={doc.id} />}
      {booked && sign * doc.settlement.balance_minor < 0 && (
        <PaidTwice token={token} kind="incoming" documentId={doc.id} reload={doc.payments}
          onMerged={() => { getIncoming(token, doc.id).then(onChange).catch(showApiError) }} />
      )}
      <ul className="space-y-1 text-xs">
        {doc.payments.map(p => (
          <li key={p.id} className="flex items-center gap-2">
            <span className="text-ink-3 w-24">{formatDate(p.paid_on)}</span>
            <span className="tabular-nums"><Money minor={sign * p.amount_minor} currency={doc.currency} /></span>
            {p.note && <span className="text-ink-4 truncate">{p.note}</span>}
            <PaidViaBank link={viaBank[p.id]} />
            <button type="button" aria-label={t('payments.remove', { amount: formatMoney(sign * p.amount_minor, doc.currency) })}
              onClick={() => { void remove(p.id) }} className="ml-auto text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
          </li>
        ))}
      </ul>
      {adding && (
        <div className="flex flex-wrap items-end gap-2">
          <label className="text-2xs text-ink-4">{say('date')}<input type="date" max={today()} value={paidOn} onChange={e => setPaidOn(e.target.value)} className={`${field} block`} /></label>
          <label className="text-2xs text-ink-4">{t('payments.amount')}<input value={amount} inputMode="decimal" onChange={e => setAmount(e.target.value)} className={`${field} block w-24 text-right`} /></label>
          <label className="text-2xs text-ink-4 flex-1 min-w-32">{t('payments.note')}<input value={note} onChange={e => setNote(e.target.value)} className={`${field} block w-full`} /></label>
          <button type="button" onClick={() => { void record() }} className="px-3 py-1 rounded-md bg-accent-solid text-white text-xs">{t('payments.save')}</button>
          <button type="button" onClick={() => setAdding(false)} className="px-2 py-1 text-xs text-ink-3">{t('payments.cancel')}</button>
        </div>
      )}
      {booked && (
        <p className="text-xs text-ink-2 flex justify-between border-t border-line pt-1">
          <span>{say('balance')}</span>
          <span className="tabular-nums font-medium" data-testid="incoming-balance"><Money minor={sign * doc.settlement.balance_minor} currency={doc.currency} /></span>
        </p>
      )}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
    </section>
  )
}
