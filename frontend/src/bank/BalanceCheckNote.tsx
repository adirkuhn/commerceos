import { useEffect, useState } from 'react'
import { Scale } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { getBalanceCheck } from './api'
import type { BankBalanceCheckResult } from './types'

// BalanceCheckNote compares the balance the bank last reported (through a
// live connection) with the account's own on the same day, and shows the
// difference when there is one: a duplicate or a missing row shows up the
// day it happens. Nothing shows when they agree or no bank reported one;
// a bank that gives no booked balance is said so, with its types (#328).
export function BalanceCheckNote({ token, accountId, currency, reload, onError }: {
  token: string
  accountId: string
  currency: string
  reload: number
  onError: (message: string) => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [result, setResult] = useState<BankBalanceCheckResult | null>(null)

  useEffect(() => {
    let live = true
    getBalanceCheck(token, accountId)
      .then(r => { if (live) setResult(r) })
      .catch(e => { if (live) { setResult(null); onError(apiErrorText(e) ?? t('balanceCheck.failed')) } })
    return () => { live = false }
  }, [token, accountId, reload, onError, t])

  const unusable = result?.unusable_balance_types ?? []
  if (unusable.length > 0) {
    // The bank gives only balances with pending items (#328): nothing to
    // compare the booked transactions with.
    return (
      <p role="status" className="flex flex-wrap items-center gap-1 border-b border-line px-5 py-1.5 text-xs text-ink-3">
        <Scale size={13} className="text-ink-4" />
        <span>{t('balanceCheck.unusable', { types: unusable.join(', ') })}</span>
      </p>
    )
  }
  const check = result?.check
  if (!check || check.difference_minor === 0) return null
  return (
    <p role="status" className="flex flex-wrap items-center gap-1 border-b border-line bg-warning/5 px-5 py-1.5 text-xs text-ink-3">
      <Scale size={13} className="text-warning" />
      <span className="font-medium text-ink">{t('balanceCheck.title')}</span>
      <span>{t('balanceCheck.bank', { date: formatDate(check.reported_on) })}</span>
      <Money minor={check.reported_minor} currency={currency} className="tabular-nums text-ink" />
      <span>· {t('balanceCheck.own')}</span>
      <Money minor={check.own_minor} currency={currency} className="tabular-nums text-ink" />
      <span>· {t('balanceCheck.difference')}</span>
      <Money minor={check.difference_minor} currency={currency} className="tabular-nums font-medium text-warning" />
      <span className="text-ink-4">{t('balanceCheck.hint')}</span>
    </p>
  )
}
