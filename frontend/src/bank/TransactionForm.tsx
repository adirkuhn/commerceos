import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'
import { parseMinor } from '../invoices/numbers'
import { createTransaction, updateTransaction } from './api'
import type { BankTransaction } from './types'
import { useDateFormat } from '../format/DateFormatProvider'
import { amountText, backdrop, input, label, overlay, panel, primary, secondary } from './ui'

// Types in a transaction by hand (cash, mostly), or changes one that was.
export function TransactionForm({ token, accountId, transaction, onSaved, onClose }: {
  token: string
  accountId: string
  transaction?: BankTransaction
  onSaved: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('bank')
  const { today } = useDateFormat()
  const [date, setDate] = useState(transaction?.booking_date ?? today())
  const [out, setOut] = useState(transaction ? transaction.amount_minor < 0 : true)
  const [amount, setAmount] = useState(transaction ? amountText(transaction.amount_minor) : '')
  const [counterparty, setCounterparty] = useState(transaction?.counterparty_name ?? '')
  const [iban, setIban] = useState(transaction?.counterparty_iban ?? '')
  const [description, setDescription] = useState(transaction?.description ?? '')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    const minor = parseMinor(amount)
    if (minor === null || minor <= 0) {
      setError(t('tx.amountInvalid'))
      return
    }
    const body = { booking_date: date, amount_minor: out ? -minor : minor, counterparty_name: counterparty, counterparty_iban: iban, description }
    setSaving(true)
    setError('')
    try {
      if (transaction) await updateTransaction(token, transaction.id, body)
      else await createTransaction(token, accountId, body)
      onSaved()
    } catch (err) {
      setError(apiErrorText(err) ?? '')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{transaction ? t('tx.editTitle') : t('tx.newTitle')}</h3>
        <div className="grid grid-cols-3 gap-3">
          <div>
            <label htmlFor="tx-date" className={label}>{t('tx.date')}</label>
            <input id="tx-date" type="date" required max={today()} value={date} onChange={e => setDate(e.target.value)} className={input} />
          </div>
          <div>
            <label htmlFor="tx-direction" className={label}>{t('tx.direction')}</label>
            <select id="tx-direction" value={out ? 'out' : 'in'} onChange={e => setOut(e.target.value === 'out')} className={input}>
              <option value="in">{t('tx.in')}</option>
              <option value="out">{t('tx.out')}</option>
            </select>
          </div>
          <div>
            <label htmlFor="tx-amount" className={label}>{t('tx.amount')}</label>
            <input id="tx-amount" autoFocus required inputMode="decimal" placeholder="0.00" value={amount} onChange={e => setAmount(e.target.value)} className={input} />
          </div>
        </div>
        <div>
          <label htmlFor="tx-counterparty" className={label}>{t('tx.counterparty')}</label>
          <input id="tx-counterparty" maxLength={500} value={counterparty} onChange={e => setCounterparty(e.target.value)} className={input} />
        </div>
        <div>
          <label htmlFor="tx-iban" className={label}>{t('tx.iban')}</label>
          <input id="tx-iban" value={iban} onChange={e => setIban(e.target.value)} className={`${input} font-mono`} autoComplete="off" />
        </div>
        <div>
          <label htmlFor="tx-description" className={label}>{t('tx.description')}</label>
          <input id="tx-description" maxLength={500} value={description} onChange={e => setDescription(e.target.value)} className={input} />
        </div>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('tx.cancel')}</button>
          <button type="submit" disabled={saving} className={primary}>{t('tx.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}
