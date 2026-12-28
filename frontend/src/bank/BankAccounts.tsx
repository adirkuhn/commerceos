import { useEffect, useState } from 'react'
import { PaymentDuplicates } from './PaymentDuplicates'
import clsx from 'clsx'
import { ArrowLeftRight, Banknote, CreditCard, Inbox, Landmark, Link2, ListChecks, Plus, Send, Upload, Wallet } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listAccounts } from './api'
import { AccountBalance } from './AccountBalance'
import { AccountForm } from './AccountForm'
import { ImportDialog } from './ImportDialog'
import type { AccountKind, BankAccount } from './types'
import { primary, secondary } from './ui'

const ICON: Record<AccountKind, typeof Landmark> = { bank: Landmark, cash: Banknote, card: CreditCard, payment_provider: Wallet }

// Groups balances by currency: accounts in different currencies are not
// added up.
function totals(accounts: BankAccount[]): [string, number][] {
  const out = new Map<string, number>()
  for (const a of accounts) if (a.active) out.set(a.currency, (out.get(a.currency) ?? 0) + a.balance_minor)
  return [...out.entries()]
}

// Bank (/bank): the shop's financial accounts with their balances. A
// statement file can be dropped in from here: it finds its account by the
// IBAN in it.
// canAdd / canImport: whether the user may add an account or import a
// statement; without them the buttons are left out.
export function BankAccounts({ token, onOpen, onRules, onPayments, onToClassify, onConnections, onMovePayments, canAdd = true, canImport = true }: {
  token: string
  onOpen: (id: string) => void
  canAdd?: boolean
  canImport?: boolean
  onRules?: () => void
  onPayments?: () => void
  onToClassify?: () => void
  onConnections?: () => void
  // Moving booked payments to another account; owners and admins only.
  onMovePayments?: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDateTime } = useDateFormat()
  const [accounts, setAccounts] = useState<BankAccount[] | null>(null)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [adding, setAdding] = useState(false)
  const [importing, setImporting] = useState(false)

  useEffect(() => {
    let live = true
    listAccounts(token)
      .then(list => { if (live) { setAccounts(list); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('accounts.loadFailed')) })
    return () => { live = false }
  }, [token, reload, t])

  const list = accounts ?? []

  return (
    <div className="flex flex-col h-full overflow-auto">
      {adding && (
        <AccountForm token={token} defaultCurrency={list[0]?.currency ?? 'EUR'} onClose={() => setAdding(false)}
          onSaved={a => { setAdding(false); onOpen(a.id) }} />
      )}
      {importing && (
        <ImportDialog token={token} accounts={list} onClose={() => setImporting(false)} onImported={() => setReload(n => n + 1)} />
      )}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('accounts.heading')}</h1>
          <p className="text-xs text-ink-4">{t('accounts.intro')}</p>
        </div>
        <div className="ml-auto flex items-center gap-2">
          {onToClassify && (
            <button type="button" onClick={onToClassify} className={secondary}><Inbox size={13} /> {t('toClassify.heading')}</button>
          )}
          {onPayments && (
            <button type="button" onClick={onPayments} className={secondary}><Send size={13} /> {t('payments.heading')}</button>
          )}
          {onConnections && (
            <button type="button" onClick={onConnections} className={secondary}><Link2 size={13} /> {t('connections.heading')}</button>
          )}
          {onRules && (
            <button type="button" onClick={onRules} className={secondary}><ListChecks size={13} /> {t('rules.heading')}</button>
          )}
          {onMovePayments && (
            <button type="button" onClick={onMovePayments} className={secondary}><ArrowLeftRight size={13} /> {t('moves.open')}</button>
          )}
          {canImport && (
            <button type="button" onClick={() => setImporting(true)} disabled={list.length === 0} className={secondary}>
              <Upload size={13} /> {t('accounts.import')}
            </button>
          )}
          {canAdd && (
            <button type="button" onClick={() => setAdding(true)} className={primary}>
              <Plus size={13} /> {t('accounts.new')}
            </button>
          )}
        </div>
      </div>
      <PaymentDuplicates token={token} reload={reload} onMerged={() => setReload(n => n + 1)} />
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      <div className="p-5 space-y-4">
        {accounts && list.length === 0 && <p className="text-xs text-ink-3">{t('accounts.empty')}</p>}
        {list.length > 0 && (
          <div className="flex flex-wrap gap-4 text-xs text-ink-3">
            {totals(list).map(([cur, sum]) => (
              <span key={cur}>{t('accounts.total', { currency: cur })}: <Money minor={sum} currency={cur} className="font-semibold text-ink tabular-nums" /></span>
            ))}
          </div>
        )}
        <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {list.map(a => {
            const Icon = ICON[a.kind]
            return (
              <li key={a.id}>
                <button type="button" onClick={() => onOpen(a.id)}
                  className={clsx('w-full text-left rounded-xl border border-line bg-raised p-4 hover:bg-hover transition-colors', !a.active && 'opacity-60')}>
                  <div className="flex items-start gap-3">
                    <span className="mt-0.5 rounded-lg bg-accent/10 p-2 text-accent"><Icon size={16} aria-hidden /></span>
                    <span className="min-w-0 flex-1">
                      <span className="block text-sm font-medium text-ink truncate">{a.name}</span>
                      <span className="block text-2xs text-ink-4">
                        {a.kind === 'payment_provider' && a.provider ? t(`provider.${a.provider}`) : t(`kind.${a.kind}`)}
                        {a.iban && <span className="font-mono"> · {a.iban}</span>}
                        {!a.active && <> · {t('accounts.inactive')}</>}
                      </span>
                    </span>
                  </div>
                  <div className="mt-3 flex items-end justify-between gap-2">
                    <AccountBalance account={a} />
                    <span className="text-right text-2xs text-ink-4">
                      <span className="block">{t('accounts.transactions', { count: a.transactions })}</span>
                      <span className="block">{t('accounts.lastImport')}: {a.last_import_at ? formatDateTime(a.last_import_at) : t('accounts.never')}</span>
                    </span>
                  </div>
                </button>
              </li>
            )
          })}
        </ul>
      </div>
    </div>
  )
}
