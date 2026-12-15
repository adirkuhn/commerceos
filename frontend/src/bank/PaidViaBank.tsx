import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'
import { listPaidLinks } from './api'
import type { PaidLink } from './types'
import { EntityLink } from '../entities/EntityLink'
import { transactionOnAccountPath } from './bankPaths'

/** Which bank transaction made each of the payments; ones typed in by hand are left out. */
export function usePaidLinks(token: string, payments: { id: string; bank_transaction_id?: string | null }[]): Record<string, PaidLink> {
  const ids = payments.filter(p => p.bank_transaction_id).map(p => p.id).join(',')
  const [links, setLinks] = useState<Record<string, PaidLink>>({})
  useEffect(() => {
    if (!ids) { setLinks({}); return }
    let live = true
    listPaidLinks(token, ids.split(','))
      .then(list => { if (live) setLinks(Object.fromEntries(list.map(l => [l.payment_id, l]))) })
      .catch(() => { if (live) setLinks({}) })
    return () => { live = false }
  }, [token, ids])
  return links
}

// PaidViaBank says a payment came from the bank, and links to the
// transaction on its account.
export function PaidViaBank({ link }: { link?: PaidLink }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  if (!link) return null
  return (
    <EntityLink type="bank-transaction" id={link.transaction_id} to={transactionOnAccountPath(link.account_id, link.transaction_id)}
      className="text-2xs text-accent hover:underline whitespace-nowrap">
      {t('paidVia', { account: link.account_name, date: formatDate(link.booking_date) })}
    </EntityLink>
  )
}
