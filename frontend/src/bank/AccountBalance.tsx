import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Money } from '../format/amountVisibility'
import { booksPath } from '../journal/booksNav'
import type { BankAccount } from './types'

// An account's balance: from the books when it is booked on a ledger
// account, so it equals the balance sheet. Where its own statement says
// otherwise the statement's balance shows below it, split as the backend
// works it out (#327): what an opening balance should cover (from before
// the books start) and what is not booked (yet). linkOpening links the
// first to the Opening balance page; off where the balance sits inside a
// clickable card.
export function AccountBalance({ account, className, linkOpening = false }: { account: BankAccount; className?: string; linkOpening?: boolean }) {
  const { t } = useTranslation('bank')
  const statement = account.statement_balance_minor
  const missing = statement === null ? 0 : account.missing_opening_minor
  const unbooked = statement === null ? 0 : account.unbooked_minor
  return (
    <span className={className}>
      <span className="block text-2xs text-ink-4 caps-label" title={account.ledger_account_id ? t('accounts.balanceHint') : undefined}>
        {t('accounts.balance')}
      </span>
      <Money minor={account.balance_minor} currency={account.currency}
        className={clsx('text-base font-semibold tabular-nums', account.balance_minor < 0 ? 'text-danger' : 'text-ink')} />
      {statement !== null && (missing !== 0 || unbooked !== 0) && (
        <span className="block text-2xs text-ink-4 tabular-nums">
          {t('accounts.perStatement')}: <Money minor={statement} currency={account.currency} />
          {missing !== 0 && (
            <span className="block text-warning">
              <Money minor={missing} currency={account.currency} /> {t('accounts.missingOpening')}
              {linkOpening && <> · <Link to={booksPath('opening')} className="underline hover:text-ink">{t('accounts.setOpening')}</Link></>}
            </span>
          )}
          {unbooked !== 0 && <span className="block text-warning"><Money minor={unbooked} currency={account.currency} /> {t('accounts.unbooked')}</span>}
        </span>
      )}
    </span>
  )
}
