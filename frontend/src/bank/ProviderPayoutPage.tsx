import { useEffect, useState } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { EntityLink } from '../entities/EntityLink'
import { getAccount, getProviderPayout } from './api'
import type { BankAccount, ProviderPayoutDetail } from './types'

const TH = 'px-3 py-2 font-medium text-ink-4 caps-label'

// One payout of a payment provider (/bank/payouts/<id>): what it
// collected, the refunds and chargebacks, the fees the provider kept and
// the net paid out, the bank row that received it, and every movement it
// settles with the shop's payment each was matched with.
export function ProviderPayoutPage({ token, id, onBack }: { token: string; id: string; onBack: (accountId?: string) => void }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [payout, setPayout] = useState<ProviderPayoutDetail | null>(null)
  const [account, setAccount] = useState<BankAccount | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getProviderPayout(token, id)
      .then(async p => {
        const a = await getAccount(token, p.account_id)
        if (live) { setPayout(p); setAccount(a) }
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('payouts.loadFailed')) })
    return () => { live = false }
  }, [token, id, t])

  const cur = account?.currency ?? ''
  const totals = payout?.totals
  return (
    <div className="flex flex-col h-full">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={() => onBack(payout?.account_id)} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {account ? account.name : t('account.back')}
        </button>
        {payout && (
          <div className="min-w-0">
            <h1 className="text-sm font-semibold text-ink font-mono truncate">{payout.external_id}</h1>
            <p className="text-2xs text-ink-4">{t('payouts.paidOn', { date: formatDate(payout.paid_on) })}</p>
          </div>
        )}
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {payout && totals && (
        <div className="flex-1 overflow-auto">
          <dl className="grid grid-cols-2 sm:grid-cols-5 gap-3 px-5 py-4 border-b border-line text-xs">
            <div><dt className="text-2xs text-ink-4">{t('payouts.col.gross')}</dt><dd className="tabular-nums"><Money minor={totals.charges_minor} currency={cur} /></dd></div>
            <div><dt className="text-2xs text-ink-4">{t('payouts.col.refunds')}</dt><dd className="tabular-nums"><Money minor={totals.refunds_minor} currency={cur} /></dd></div>
            <div><dt className="text-2xs text-ink-4">{t('payouts.col.disputes')}</dt><dd className="tabular-nums"><Money minor={totals.disputes_minor + totals.other_minor} currency={cur} /></dd></div>
            <div><dt className="text-2xs text-ink-4">{t('payouts.col.fees')}</dt><dd className="tabular-nums"><Money minor={-totals.fees_minor} currency={cur} /></dd></div>
            <div><dt className="text-2xs text-ink-4">{t('payouts.col.net')}</dt><dd className="tabular-nums font-semibold"><Money minor={totals.net_minor} currency={cur} /></dd></div>
          </dl>
          <p className="px-5 py-2 text-xs text-ink-3 border-b border-line">
            {payout.bank_transaction_id
              ? <EntityLink type="bank-transaction" id={payout.bank_transaction_id} className="text-accent hover:underline">{t('payouts.bankRow')}</EntityLink>
              : t('payouts.noBankRow')}
            {payout.fee_transaction_id && (
              <> · <EntityLink type="bank-transaction" id={payout.fee_transaction_id} className="text-accent hover:underline">{t('payouts.feeRow')}</EntityLink></>
            )}
          </p>
          <table className="w-full text-xs">
            <thead className="sticky top-0 bg-sunken border-b border-line">
              <tr>
                <th className={`${TH} text-left`}>{t('payouts.col.date')}</th>
                <th className={`${TH} text-left`}>{t('payouts.col.kind')}</th>
                <th className={`${TH} text-left hidden md:table-cell`}>{t('payouts.col.description')}</th>
                <th className={`${TH} text-right`}>{t('payouts.col.gross')}</th>
                <th className={`${TH} text-right`}>{t('payouts.col.fees')}</th>
                <th className={`${TH} text-right`}>{t('payouts.col.net')}</th>
                <th className={`${TH} text-left`}>{t('payouts.col.payment')}</th>
              </tr>
            </thead>
            <tbody>
              {payout.lines.map(l => (
                <tr key={l.id} className="border-b border-line/60">
                  <td className="px-3 py-2 whitespace-nowrap text-ink-2">{formatDate(l.occurred_on)}</td>
                  <td className="px-3 py-2">{t(`payouts.kind.${l.kind}`)}</td>
                  <td className="px-3 py-2 hidden md:table-cell text-ink-3">
                    <span className="line-clamp-2 max-w-md">{l.description}</span>
                    {(l.payment_ref || l.charge_ref) && <span className="block text-2xs text-ink-4 font-mono">{l.payment_ref || l.charge_ref}</span>}
                  </td>
                  <td className="px-3 py-2 text-right tabular-nums"><Money minor={l.gross_minor} currency={cur} /></td>
                  <td className="px-3 py-2 text-right tabular-nums">{l.fee_minor !== 0 && <Money minor={-l.fee_minor} currency={cur} />}</td>
                  <td className="px-3 py-2 text-right tabular-nums"><Money minor={l.net_minor} currency={cur} /></td>
                  <td className={clsx('px-3 py-2', !l.invoice_id && !l.transaction_id && (l.kind === 'charge' || l.kind === 'refund') && 'text-warning')}>
                    {l.invoice_id
                      ? <EntityLink type="invoice" id={l.invoice_id} className="text-accent hover:underline">{l.invoice_number || t('payouts.invoice')}</EntityLink>
                      : l.transaction_id
                        ? <EntityLink type="bank-transaction" id={l.transaction_id} className="text-accent hover:underline">{t('payouts.toMatch')}</EntityLink>
                        : (l.kind === 'charge' || l.kind === 'refund') ? t('payouts.notLinked') : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
