import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import clsx from 'clsx'
import { ArrowLeft, BookOpen, FileSpreadsheet, Link2, Pencil, Plus, Sparkles, Trash2, Upload } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { SearchField } from '../pricelist/SearchField'
import Pagination from '../components/common/Pagination'
import { useConfirm } from '../components/common/useConfirm'
import { deleteAccount, deleteTransaction, getAccount, listAccounts, listImports, listProposals, listTransactions, searchProposals, undoImport } from './api'
import { AccountBalance } from './AccountBalance'
import { AccountForm } from './AccountForm'
import { BalanceCheckNote } from './BalanceCheckNote'
import { DuplicatesPanel } from './DuplicatesPanel'
import { ImportDialog } from './ImportDialog'
import { PayoutsSection } from './PayoutsSection'
import { PayoutSyncSection } from './PayoutSyncSection'
import { MatchPanel, StateBadge } from './MatchPanel'
import { ReviewList } from './ReviewList'
import { TransactionForm } from './TransactionForm'
import type { BankAccount, BankImport, BankTransaction } from './types'
import { primary, secondary } from './ui'
import { MATCH_PARAM } from './bankPaths'

const PER_PAGE = 50
const DIRECTIONS = ['all', 'in', 'out'] as const
type Direction = typeof DIRECTIONS[number]
const STATES = ['all', 'open', 'review', 'matched'] as const
type StateFilter = typeof STATES[number]
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// The ledger account's page in the books: every payment and payout
// booked on the account, also those with no transaction of its own.
const ledgerAccountPath = (id: string) => `/bookkeeping/accounts/${encodeURIComponent(id)}`

// One account (/bank/<id>): its balance, its transactions newest first,
// and its recent statement imports. Transactions typed in by hand can be
// changed; ones from a statement are as the bank sent them.
export function BankAccountPage({ token, id, onBack }: { token: string; id: string; onBack: () => void }) {
  const { t } = useTranslation('bank')
  const { formatDate, formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [account, setAccount] = useState<BankAccount | null>(null)
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [txs, setTxs] = useState<BankTransaction[] | null>(null)
  const [total, setTotal] = useState(0)
  const [imports, setImports] = useState<BankImport[]>([])
  const [page, setPage] = useState(1)
  const [direction, setDirection] = useState<Direction>('all')
  const [query, setQuery] = useState('')
  const [search, setSearch] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [editing, setEditing] = useState(false)
  const [importing, setImporting] = useState<false | 'statement' | 'payouts'>(false)
  const [txForm, setTxForm] = useState<BankTransaction | 'new' | null>(null)
  const [stateFilter, setStateFilter] = useState<StateFilter>('all')
  const [toReview, setToReview] = useState(0)
  const [searching, setSearching] = useState(false)
  const [searched, setSearched] = useState('')
  const reviewing = stateFilter === 'review'
  const [params, setParams] = useSearchParams()
  const matching = params.get(MATCH_PARAM)
  const openMatch = (txId: string | null) => setParams(p => {
    const next = new URLSearchParams(p)
    if (txId) next.set(MATCH_PARAM, txId)
    else next.delete(MATCH_PARAM)
    return next
  }, { replace: true })

  useEffect(() => {
    const timeout = setTimeout(() => setSearch(query), 300)
    return () => clearTimeout(timeout)
  }, [query])

  useEffect(() => { setPage(1) }, [direction, search, from, to, stateFilter])

  useEffect(() => {
    let live = true
    Promise.all([getAccount(token, id), listImports(token, id), listAccounts(token)])
      .then(([a, imp, all]) => { if (live) { setAccount(a); setImports(imp); setAccounts(all) } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('account.loadFailed')) })
    return () => { live = false }
  }, [token, id, reload, t])

  useEffect(() => {
    let live = true
    listProposals(token, { account_id: id, per_page: 1 })
      .then(p => { if (live) setToReview(p.meta.total) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('account.loadFailed')) })
    return () => { live = false }
  }, [token, id, reload, t])

  useEffect(() => {
    if (reviewing) return
    let live = true
    listTransactions(token, {
      account_id: id, page, per_page: PER_PAGE, q: search || undefined, from: from || undefined, to: to || undefined,
      direction: direction === 'all' ? undefined : direction, state: stateFilter === 'all' ? undefined : stateFilter,
    })
      .then(p => { if (live) { setTxs(p.data); setTotal(p.meta.total) } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('account.loadFailed')) })
    return () => { live = false }
  }, [token, id, page, search, from, to, direction, stateFilter, reviewing, reload, t])

  const refresh = () => setReload(n => n + 1)

  async function lookForMatches() {
    setSearching(true)
    setSearched('')
    setError('')
    try {
      const run = await searchProposals(token)
      setSearched(t('match.review.searched', { count: run.added, checked: run.checked, open: run.open }))
      refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.failed'))
    } finally {
      setSearching(false)
    }
  }

  // The next transaction still to match after the one open: on this page
  // if there is one, else the newest open one of the account.
  async function nextOpen() {
    const list = txs ?? []
    const at = list.findIndex(x => x.id === matching)
    const later = list.slice(at + 1).find(x => x.state !== 'matched' && x.id !== matching)
    if (later) { openMatch(later.id); return }
    try {
      const p = await listTransactions(token, { account_id: id, state: 'open', per_page: 2 })
      const other = p.data.find(x => x.id !== matching)
      openMatch(other?.id ?? null)
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  async function removeTx(tx: BankTransaction) {
    if (!(await confirm({ title: t('account.confirmDeleteTx'), confirmLabel: t('account.deleteTx'), destructive: true }))) return
    try {
      await deleteTransaction(token, tx.id)
      refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  async function undo(i: BankImport) {
    if (!(await confirm({ title: t('account.confirmUndo', { count: i.added }), confirmLabel: t('account.undoConfirmLabel'), destructive: true }))) return
    try {
      await undoImport(token, i.id)
      refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  async function removeAccount() {
    if (!account || !(await confirm({ title: t('form.confirmDelete', { name: account.name }), confirmLabel: t('form.delete'), destructive: true }))) return
    try {
      await deleteAccount(token, account.id)
      onBack()
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  const filtered = direction !== 'all' || stateFilter !== 'all' || !!search || !!from || !!to

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      {editing && account && (
        <AccountForm token={token} account={account} defaultCurrency={account.currency} onClose={() => setEditing(false)}
          onSaved={a => { setEditing(false); setAccount(a) }} />
      )}
      {importing && <ImportDialog token={token} accounts={accounts} accountId={id} payouts={importing === 'payouts'}
        onClose={() => setImporting(false)} onImported={refresh} />}
      {matching && (
        <MatchPanel token={token} transactionId={matching} accounts={accounts} onClose={() => openMatch(null)}
          onNext={() => { void nextOpen() }} onChanged={refresh} />
      )}
      {txForm && (
        <TransactionForm token={token} accountId={id} transaction={txForm === 'new' ? undefined : txForm}
          onClose={() => setTxForm(null)} onSaved={() => { setTxForm(null); refresh() }} />
      )}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('account.back')}
        </button>
        {account && (
          <div className="min-w-0">
            <h1 className="text-sm font-semibold text-ink truncate">{account.name}</h1>
            <p className="text-2xs text-ink-4">
              {account.kind === 'payment_provider' && account.provider ? t(`provider.${account.provider}`) : t(`kind.${account.kind}`)}
              {account.iban && <span className="font-mono"> · {account.iban}</span>}
              {!account.active && <> · {t('accounts.inactive')}</>}
            </p>
          </div>
        )}
        {account && (
          <div className="ml-4 flex items-end gap-3">
            <AccountBalance account={account} linkOpening />
            {account.ledger_account_id && (
              <Link to={ledgerAccountPath(account.ledger_account_id)} title={t('accounts.inBooksHint')}
                className="flex items-center gap-1 text-2xs text-accent hover:underline">
                <BookOpen size={12} aria-hidden /> {t('accounts.inBooks')}
              </Link>
            )}
          </div>
        )}
        <div className="ml-auto flex items-center gap-2">
          <button type="button" onClick={() => setEditing(true)} disabled={!account} className={secondary}><Pencil size={13} /> {t('account.edit')}</button>
          {account && account.transactions === 0 && (
            <button type="button" onClick={() => { void removeAccount() }} className={`${secondary} text-danger`}><Trash2 size={13} /> {t('form.delete')}</button>
          )}
          <button type="button" onClick={() => { void lookForMatches() }} disabled={!account || searching} title={t('match.review.searchHint')}
            className={secondary}><Sparkles size={13} /> {searching ? t('match.review.searching') : t('match.review.search')}</button>
          <button type="button" onClick={() => { openMatch(null); void nextOpen() }} disabled={!account} className={secondary}><Link2 size={13} /> {t('match.start')}</button>
          {account?.kind === 'payment_provider' && (
            <button type="button" onClick={() => setImporting('payouts')} disabled={!account.active} title={t('payouts.importHint')}
              className={secondary}><FileSpreadsheet size={13} /> {t('payouts.import')}</button>
          )}
          <button type="button" onClick={() => setImporting('statement')} disabled={!account?.active} className={secondary}><Upload size={13} /> {t('account.import')}</button>
          <button type="button" onClick={() => setTxForm('new')} disabled={!account?.active} className={primary}><Plus size={13} /> {t('account.add')}</button>
        </div>
      </div>
      {account && !account.ledger_account_id && <p className="px-5 py-1.5 text-2xs text-ink-4 border-b border-line">{t('accounts.notBooked')}</p>}
      {account && <BalanceCheckNote token={token} accountId={id} currency={account.currency} reload={reload} onError={setError} />}
      <DuplicatesPanel token={token} accountId={id} reload={reload} onChanged={refresh} />
      {account?.kind === 'payment_provider' && account.provider && <PayoutSyncSection token={token} accountId={id} provider={account.provider} onSynced={refresh} />}
      {account?.kind === 'payment_provider' && <PayoutsSection token={token} accountId={id} currency={account.currency} reload={reload} />}
      <div className="flex flex-wrap items-end gap-3 px-5 py-2.5 border-b border-line">
        <div role="group" aria-label={t('account.filter.label')} className="flex rounded-lg border border-line bg-raised p-0.5">
          {DIRECTIONS.map(d => (
            <button key={d} type="button" aria-pressed={direction === d} onClick={() => setDirection(d)}
              className={clsx('px-2.5 py-1 text-xs rounded-md', direction === d ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:text-ink')}>
              {t(`account.filter.${d}`)}
            </button>
          ))}
        </div>
        <div role="group" aria-label={t('match.filterLabel')} className="flex rounded-lg border border-line bg-raised p-0.5">
          {STATES.map(s => (
            <button key={s} type="button" aria-pressed={stateFilter === s} onClick={() => setStateFilter(s)}
              className={clsx('px-2.5 py-1 text-xs rounded-md', stateFilter === s ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:text-ink')}>
              {t(`match.filter.${s}`)}
              {s === 'review' && toReview > 0 && (
                <span className="ml-1 rounded-full bg-accent text-white px-1.5 text-2xs tabular-nums">{toReview}</span>
              )}
            </button>
          ))}
        </div>
        <div className="flex-1 min-w-48 max-w-sm"><SearchField label={t('account.search')} value={query} onChange={setQuery} /></div>
        <label className="text-2xs text-ink-4">{t('account.from')}
          <input type="date" value={from} onChange={e => setFrom(e.target.value)} className="ml-1 rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink" />
        </label>
        <label className="text-2xs text-ink-4">{t('account.to')}
          <input type="date" value={to} onChange={e => setTo(e.target.value)} className="ml-1 rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink" />
        </label>
        {!reviewing && <span className="text-xs text-ink-4">{t('account.count', { count: total })}</span>}
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {searched && <p role="status" className="px-5 py-2 text-xs text-ink-3">{searched}</p>}
      <div className="flex-1 overflow-auto">
        {reviewing && <ReviewList token={token} accountId={id} reload={reload} onChanged={refresh} onOpen={openMatch} />}
        {!reviewing && <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left`}>{t('account.col.date')}</th>
              <th className={`${TH} text-left`}>{t('account.col.counterparty')}</th>
              <th className={`${TH} text-left hidden md:table-cell`}>{t('account.col.description')}</th>
              <th className={`${TH} text-right`}>{t('account.col.amount')}</th>
              <th className={`${TH} text-left`}>{t('match.col')}</th>
              <th className={`${TH} text-left hidden sm:table-cell`}>{t('account.col.source')}</th>
              <th className="w-16" />
            </tr>
          </thead>
          <tbody>
            {txs && txs.length === 0 && (
              <tr><td colSpan={7} className="px-5 py-8 text-center text-ink-3">{filtered ? t('account.emptyFiltered') : t('account.empty')}</td></tr>
            )}
            {(txs ?? []).map(tx => (
              <tr key={tx.id} onClick={() => openMatch(tx.id)} aria-selected={tx.id === matching}
                className={clsx('border-b border-line/60 hover:bg-hover/50 cursor-pointer', tx.id === matching && 'bg-accent/5')}>
                <td className="px-3 py-2 whitespace-nowrap text-ink-2">{formatDate(tx.booking_date)}</td>
                <td className="px-3 py-2 min-w-0">
                  <span className="block text-ink truncate max-w-64">{tx.counterparty_name || '—'}</span>
                  {tx.counterparty_iban && <span className="block text-2xs text-ink-4 font-mono">{tx.counterparty_iban}</span>}
                </td>
                <td className="px-3 py-2 hidden md:table-cell text-ink-3"><span className="line-clamp-2 max-w-md">{tx.description}</span></td>
                <td className={clsx('px-3 py-2 text-right tabular-nums whitespace-nowrap', tx.amount_minor < 0 ? 'text-ink' : 'text-success')}>
                  <Money minor={tx.amount_minor} currency={tx.currency} />
                </td>
                <td className="px-3 py-2"><StateBadge state={tx.state} /></td>
                <td className="px-3 py-2 hidden sm:table-cell text-2xs text-ink-4">{t(`source.${tx.source}`)}</td>
                <td className="px-2 py-2 text-right whitespace-nowrap" onClick={e => e.stopPropagation()}>
                  {tx.source === 'manual' && (
                    <>
                      <button type="button" onClick={() => setTxForm(tx)} aria-label={t('account.editTx')} className="p-1 text-ink-4 hover:text-ink"><Pencil size={12} /></button>
                      <button type="button" onClick={() => { void removeTx(tx) }} aria-label={t('account.deleteTx')} className="p-1 text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>}
        {!reviewing && total > PER_PAGE && <div className="px-5 py-3"><Pagination page={page} pageSize={PER_PAGE} totalItems={total} onPageChange={setPage} /></div>}
        {imports.length > 0 && (
          <section className="px-5 py-4 border-t border-line">
            <h2 className="text-2xs font-semibold text-ink-4 caps-label mb-1.5">{t('account.imports')}</h2>
            <ul className="space-y-0.5 text-2xs text-ink-3">
              {imports.map(i => (
                <li key={i.id}>
                  {formatDateTime(i.created_at)} · {i.adopted > 0
                    ? t('account.importLineAdopted', { format: t(`format.${i.format}`), added: i.added, skipped: i.skipped, adopted: i.adopted })
                    : t('account.importLine', { format: t(`format.${i.format}`), added: i.added, skipped: i.skipped })}
                  {i.added > 0 && (
                    <button type="button" onClick={() => { void undo(i) }} className="ml-2 text-accent hover:underline">{t('account.undoImport')}</button>
                  )}
                </li>
              ))}
            </ul>
          </section>
        )}
      </div>
    </div>
  )
}
