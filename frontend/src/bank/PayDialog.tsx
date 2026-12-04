import { useState } from 'react'
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { parseMinor } from '../invoices/numbers'
import { checkBatch, createBatch } from './api'
import type { BankAccount, Payee, PaymentBatch, PaymentBatchInput } from './types'
import { amountText, backdrop, errorCodeText, input, label, overlay, panel, primary, secondary } from './ui'

function todayISO(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

// PayDialog makes a payment batch of the picked documents: the bank
// account it is paid from, the payment date, and how much of each (what is
// still open, or less). Documents that cannot be paid say why.
export function PayDialog({ token, payees, accounts, onClose, onMade }: {
  token: string
  payees: Payee[]
  accounts: BankAccount[]
  onClose: () => void
  onMade: (b: PaymentBatch) => void
}) {
  const { t } = useTranslation('bank')
  const usable = accounts.filter(a => a.kind === 'bank' && a.active && a.iban !== '' && a.currency === 'EUR')
  const [accountId, setAccountId] = useState(usable[0]?.id ?? '')
  const [date, setDate] = useState(todayISO)
  const [amounts, setAmounts] = useState<Record<string, string>>(() =>
    Object.fromEntries(payees.map(p => [p.document_id, amountText(p.open_minor)])))
  const [problems, setProblems] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const minorOf = (id: string) => parseMinor(amounts[id] ?? '')
  const total = payees.reduce((sum, p) => sum + Math.abs(minorOf(p.document_id) ?? 0), 0)

  async function submit() {
    setError('')
    setProblems({})
    for (const p of payees) {
      const m = minorOf(p.document_id)
      if (m === null || m <= 0 || m > p.open_minor) {
        setProblems({ [p.document_id]: 'BANK_BATCH_AMOUNT' })
        return
      }
    }
    const body: PaymentBatchInput = {
      account_id: accountId, execution_date: date,
      items: payees.map(p => ({ document_id: p.document_id, amount_minor: minorOf(p.document_id) ?? undefined })),
    }
    setBusy(true)
    try {
      const found = await checkBatch(token, body)
      if (found.length > 0) {
        setProblems(Object.fromEntries(found.map(f => [f.document_id, f.code])))
        return
      }
      onMade(await createBatch(token, body))
    } catch (e) {
      setError(apiErrorText(e) ?? t('payments.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={overlay} role="dialog" aria-modal="true" aria-label={t('payments.dialogTitle')}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-2xl`}>
        <div className="flex items-start gap-3 mb-3">
          <div className="flex-1">
            <h2 className="text-sm font-semibold text-ink">{t('payments.dialogTitle')}</h2>
            <p className="text-xs text-ink-4">{t('payments.dialogIntro')}</p>
          </div>
          <button type="button" onClick={onClose} aria-label={t('payments.close')} className="p-1 text-ink-4 hover:text-ink"><X size={15} /></button>
        </div>
        {usable.length === 0
          ? <p role="alert" className="text-xs text-warning">{t('payments.noAccount')}</p>
          : (
            <div className="grid grid-cols-2 gap-3 mb-3">
              <div>
                <label htmlFor="pay-account" className={label}>{t('payments.account')}</label>
                <select id="pay-account" value={accountId} onChange={e => setAccountId(e.target.value)} className={input}>
                  {usable.map(a => <option key={a.id} value={a.id}>{a.name} · {a.iban}</option>)}
                </select>
              </div>
              <div>
                <label htmlFor="pay-date" className={label}>{t('payments.date')}</label>
                <input id="pay-date" type="date" value={date} min={todayISO()} onChange={e => setDate(e.target.value)} className={input} />
              </div>
            </div>
          )}
        {payees.length === 0
          ? <p className="text-xs text-ink-4">{t('payments.nothingPicked')}</p>
          : (
            <table className="w-full text-xs">
              <tbody className="divide-y divide-line/60">
                {payees.map(p => (
                  <tr key={p.document_id}>
                    <td className="py-1.5 pr-2">
                      <span className="block text-ink">{p.reference || '—'} <span className="text-ink-4">· {p.supplier_name}</span></span>
                      <span className="block text-2xs text-ink-4 font-mono">{p.iban}</span>
                      {problems[p.document_id] && <span role="alert" className="block text-2xs text-danger">{errorCodeText(problems[p.document_id])}</span>}
                    </td>
                    <td className="py-1.5 pr-2 text-right text-ink-4">
                      {t('payments.open')} <Money minor={p.open_minor} currency={p.currency} />
                    </td>
                    <td className="py-1.5 w-28">
                      <input value={amounts[p.document_id] ?? ''} inputMode="decimal" className={`${input} text-right`}
                        aria-label={t('payments.amountFor', { name: p.reference || p.supplier_name })}
                        onChange={e => setAmounts(a => ({ ...a, [p.document_id]: e.target.value }))} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        {error && <p role="alert" className="mt-2 text-xs text-danger">{error}</p>}
        <div className="mt-4 flex items-center gap-2">
          <span className="text-xs text-ink-3">{t('payments.total')} <Money minor={total} currency="EUR" className="font-semibold text-ink tabular-nums" /></span>
          <button type="button" onClick={onClose} className={`${secondary} ml-auto`}>{t('payments.cancel')}</button>
          <button type="button" disabled={busy || usable.length === 0 || payees.length === 0 || !accountId} onClick={() => { void submit() }} className={primary}>
            {t('payments.create')}
          </button>
        </div>
      </div>
    </div>
  )
}
