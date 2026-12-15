import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import type { BankAccount } from './types'

// An account's balance: from the books when it is booked on a ledger
// account, so it equals the balance sheet. Where its own statement says
// otherwise the statement's balance shows below it, with what of the
// statement is not booked (yet).
export function AccountBalance({ account, className }: { account: BankAccount; className?: string }) {
  const { t } = useTranslation('bank')
  const statement = account.statement_balance_minor
  const unbooked = statement === null ? 0 : statement - account.balance_minor
  return (
    <span className={className}>
      <span className="block text-2xs text-ink-4 caps-label" title={account.ledger_account_id ? t('accounts.balanceHint') : undefined}>
        {t('accounts.balance')}
      </span>
      <Money minor={account.balance_minor} currency={account.currency}
        className={clsx('text-base font-semibold tabular-nums', account.balance_minor < 0 ? 'text-danger' : 'text-ink')} />
      {statement !== null && unbooked !== 0 && (
        <span className="block text-2xs text-ink-4 tabular-nums">
          {t('accounts.perStatement')}: <Money minor={statement} currency={account.currency} />
          <span className="block text-warning"><Money minor={unbooked} currency={account.currency} /> {t('accounts.unbooked')}</span>
        </span>
      )}
    </span>
  )
}
