import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import Pagination from '../components/common/Pagination'
import { listPayouts } from './api'
import { entityPath } from '../entities/entityTypes'
import type { ProviderPayout } from './types'

const PER_PAGE = 20
// PAGE_PARAM keeps the page in the URL, beside the account page's own.
const PAGE_PARAM = 'payouts_page'
const TH = 'px-3 py-2 font-medium text-ink-4 caps-label'

// A payment provider account's payouts (from its payout reports), latest
// first: per payout what it collected, the refunds and chargebacks, the
// fees the provider kept and the net paid out. Each opens its own page by
// a plain link: the list does not hover-card its own records.
export function PayoutsSection({ token, accountId, currency, reload }: {
  token: string
  accountId: string
  currency: string
  reload: number
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [params, setParams] = useSearchParams()
  const page = Math.max(1, Math.floor(Number(params.get(PAGE_PARAM))) || 1)
  const setPage = (n: number) => setParams(p => {
    const next = new URLSearchParams(p)
    if (n > 1) next.set(PAGE_PARAM, String(n))
    else next.delete(PAGE_PARAM)
    return next
  })
  const [payouts, setPayouts] = useState<ProviderPayout[] | null>(null)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listPayouts(token, accountId, { page, per_page: PER_PAGE })
      .then(p => { if (live) { setPayouts(p.data); setTotal(p.meta.total); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('payouts.loadFailed')) })
    return () => { live = false }
  }, [token, accountId, page, reload, t])

  if (error) return <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>
  if (!payouts || payouts.length === 0) return null
  return (
    <section aria-labelledby="payouts-heading" className="border-b border-line">
      <h2 id="payouts-heading" className="px-5 pt-3 pb-1.5 text-2xs font-semibold text-ink-4 caps-label">{t('payouts.heading')}</h2>
      <table className="w-full text-xs">
        <thead className="bg-sunken border-y border-line">
          <tr>
            <th className={`${TH} text-left`}>{t('payouts.col.paidOn')}</th>
            <th className={`${TH} text-left`}>{t('payouts.col.payout')}</th>
            <th className={`${TH} text-right`}>{t('payouts.col.gross')}</th>
            <th className={`${TH} text-right hidden md:table-cell`}>{t('payouts.col.refunds')}</th>
            <th className={`${TH} text-right`}>{t('payouts.col.fees')}</th>
            <th className={`${TH} text-right`}>{t('payouts.col.net')}</th>
            <th className={`${TH} text-left hidden sm:table-cell`}>{t('payouts.col.bank')}</th>
          </tr>
        </thead>
        <tbody>
          {payouts.map(p => (
            <tr key={p.id} className="border-b border-line/60 hover:bg-hover/50">
              <td className="px-3 py-2 whitespace-nowrap text-ink-2">{formatDate(p.paid_on)}</td>
              <td className="px-3 py-2">
                <Link to={entityPath('provider-payout', p.id)} className="font-mono text-accent hover:underline">{p.external_id}</Link>
              </td>
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={p.totals.charges_minor} currency={currency} /></td>
              <td className="px-3 py-2 text-right tabular-nums hidden md:table-cell">
                <Money minor={p.totals.refunds_minor + p.totals.disputes_minor} currency={currency} />
              </td>
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={-p.totals.fees_minor} currency={currency} /></td>
              <td className="px-3 py-2 text-right tabular-nums font-medium"><Money minor={p.totals.net_minor} currency={currency} /></td>
              <td className="px-3 py-2 hidden sm:table-cell text-2xs text-ink-4">
                {p.bank_transaction_id ? t('payouts.matched') : t('payouts.notMatched')}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {total > PER_PAGE && <div className="px-5 py-2"><Pagination page={page} pageSize={PER_PAGE} totalItems={total} onPageChange={setPage} /></div>}
    </section>
  )
}
