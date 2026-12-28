import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import Pagination from '../../components/common/Pagination'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useQueryPage } from '../../routing/useQueryState'
import { listTransactions } from '../api'
import { transactionOnAccountPath } from '../bankPaths'
import type { BankAccount, TransactionPage } from '../types'

const PER_PAGE = 20

// OpenTransactionList: the bank transactions of every account with an
// amount nothing explains yet, newest first. Each opens on its account's
// page, where it is matched as any transaction is.
export function OpenTransactionList({ token, accounts }: { token: string; accounts: BankAccount[] }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [page, setPage] = useQueryPage('page')
  const [list, setList] = useState<TransactionPage | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    setError('')
    listTransactions(token, { state: 'open', page, per_page: PER_PAGE })
      .then(p => { if (live) setList(p) }, err => { if (live) setError(apiErrorText(err) ?? t('toClassify.failed')) })
    return () => { live = false }
  }, [token, page, t])

  const accountName = (id: string) => accounts.find(a => a.id === id)?.name ?? ''
  const rows = list?.data ?? []
  return (
    <div className="space-y-3">
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {list && rows.length === 0 && <p className="text-xs text-ink-3">{t('toClassify.bank.empty')}</p>}
      {rows.length > 0 && (
        <table className="w-full text-xs">
          <thead>
            <tr className="text-left text-2xs text-ink-4 border-b border-line">
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.bank.date')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.bank.account')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.bank.counterparty')}</th>
              <th className="py-1.5 pr-3 font-medium text-right">{t('toClassify.bank.amount')}</th>
              <th className="py-1.5 font-medium text-right">{t('toClassify.bank.open')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(tx => (
              <tr key={tx.id} className="border-b border-line hover:bg-hover">
                <td className="py-2 pr-3 whitespace-nowrap">
                  <Link to={transactionOnAccountPath(tx.account_id, tx.id)} className="text-accent hover:underline">{formatDate(tx.booking_date)}</Link>
                </td>
                <td className="py-2 pr-3">{accountName(tx.account_id)}</td>
                <td className="py-2 pr-3">
                  <span className="block">{tx.counterparty_name || '—'}</span>
                  {tx.description && <span className="block text-2xs text-ink-4 truncate max-w-md">{tx.description}</span>}
                </td>
                <td className="py-2 pr-3 text-right tabular-nums"><Money minor={tx.amount_minor} currency={tx.currency} /></td>
                <td className="py-2 text-right tabular-nums"><Money minor={tx.amount_minor - tx.linked_minor} currency={tx.currency} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {list && list.meta.total > PER_PAGE && (
        <Pagination page={page} pageSize={PER_PAGE} totalItems={list.meta.total} onPageChange={setPage} />
      )}
    </div>
  )
}
