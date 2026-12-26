import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import clsx from 'clsx'
import { ArrowRight, Search, Undo2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listLedgerAccounts } from '../bookkeeping/api'
import { offered, type LedgerAccount } from '../bookkeeping/types'
import { listInvoices } from '../invoices/api'
import { listIncoming } from '../incoming/api'
import { parseMinor } from '../invoices/numbers'
import {
  bookPayout, getMatches, getPayout, getSuggestions, linkTransaction, matchBatch, unlinkAllocation, unlinkPayment,
} from './api'
import { MATCH_KIND, matchEntity, type BankAccount, type DocumentSuggestion, type LinkInput, type MatchKind, type Matches, type Payout, type Suggestions } from './types'
import { amountText, input, primary, secondary } from './ui'
import { BookedOnNote } from './BookedOnNote'
import { EntityLink } from '../entities/EntityLink'
import { Link } from 'react-router-dom'
import { PAYMENT_METHODS_PATH } from '../paymentmethods/paths'

const h2 = 'text-2xs font-semibold text-ink-4 caps-label mb-1.5'

// Categories a transaction can be booked on: what money in or out is
// usually for.
const IN_TYPES = new Set(['revenue', 'financial', 'equity', 'current_liabilities', 'current_assets', 'long_term_liabilities'])
const OUT_TYPES = new Set(['expenses', 'cost_of_sales', 'fixed_assets', 'financial', 'taxes', 'equity', 'current_liabilities', 'current_assets'])

export function StateBadge({ state }: { state: Matches['transaction']['state'] }) {
  const { t } = useTranslation('bank')
  return (
    <span className={clsx('inline-block rounded-full px-2 py-0.5 text-2xs font-medium',
      state === 'matched' && 'bg-success/10 text-success',
      state === 'partly' && 'bg-warning/10 text-warning',
      state === 'unmatched' && 'bg-ink-4/10 text-ink-3')}>
      {t(`match.state.${state}`)}
    </span>
  )
}

interface Found { kind: MatchKind; id: string; label: string; party: string; open_minor: number }

// MatchPanel matches one transaction: what it is matched with (each match
// can be undone), what it likely pays and why, and booking the rest on a
// category, as a transfer or as a payout from a payment provider. Keys:
// 1-9 take a suggestion, n goes to the next transaction still open,
// Escape closes.
export function MatchPanel({ token, transactionId, accounts, onClose, onNext, onChanged }: {
  token: string
  transactionId: string
  accounts: BankAccount[]
  onClose: () => void
  onNext?: () => void
  onChanged: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const ref = useRef<HTMLDivElement>(null)
  const [matches, setMatches] = useState<Matches | null>(null)
  const [sugg, setSugg] = useState<Suggestions | null>(null)
  const [ledger, setLedger] = useState<LedgerAccount[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [category, setCategory] = useState('')
  const [counter, setCounter] = useState('')
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [query, setQuery] = useState('')
  const [found, setFound] = useState<Found[] | null>(null)
  const [provider, setProvider] = useState('')
  const [payout, setPayout] = useState<Payout | null>(null)
  // The fee as typed; it starts as the estimate, and is sent only once changed.
  const [fee, setFee] = useState('')
  // With a clear best suggestion the others fold away until asked for.
  const [showOthers, setShowOthers] = useState(false)
  useEffect(() => { setShowOthers(false) }, [transactionId])

  const load = useCallback(async () => {
    setError('')
    try {
      const [m, s] = await Promise.all([getMatches(token, transactionId), getSuggestions(token, transactionId)])
      setMatches(m)
      setSugg(s)
      setAmount(amountText(m.transaction.amount_minor - m.transaction.linked_minor))
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.loadFailed'))
    }
  }, [token, transactionId, t])

  useEffect(() => {
    setMatches(null); setSugg(null); setFound(null); setQuery(''); setPayout(null); setProvider(''); setNote('')
    void load()
    ref.current?.focus()
  }, [load])

  useEffect(() => {
    listLedgerAccounts(token).then(setLedger).catch(() => setLedger([]))
  }, [token])

  const tx = matches?.transaction
  const open = tx ? tx.amount_minor - tx.linked_minor : 0
  const incoming = (tx?.amount_minor ?? 0) > 0
  const sign = incoming ? 1 : -1
  const ledgerName = (id: string | null) => {
    const a = ledger.find(l => l.id === id)
    return a ? `${a.code} ${a.name}` : t('match.category')
  }
  const accountName = (id: string | null) => accounts.find(a => a.id === id)?.name ?? '—'

  const categories = useMemo(() => {
    const types = incoming ? IN_TYPES : OUT_TYPES
    const used = new Set((sugg?.categories ?? []).map(c => c.ledger_account_id))
    const list = offered(ledger).filter(l => types.has(l.type) && l.type !== 'liquid_assets')
    return [...list.filter(l => used.has(l.id)), ...list.filter(l => !used.has(l.id))]
  }, [ledger, incoming, sugg])
  const usedBefore = new Set((sugg?.categories ?? []).map(c => c.ledger_account_id))

  async function act(fn: () => Promise<Matches | void>) {
    setBusy(true)
    setError('')
    try {
      const m = await fn()
      if (m) setMatches(m)
      onChanged()
      await load()
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.failed'))
    } finally {
      setBusy(false)
    }
  }

  const link = (input: LinkInput) => act(() => linkTransaction(token, transactionId, input))

  function typedAmount(): number | undefined {
    const minor = parseMinor(amount)
    if (minor === null || minor === 0) return undefined
    return Math.abs(minor) * sign
  }

  function takeSuggestion(s: DocumentSuggestion | Found) {
    void link(s.kind === MATCH_KIND.invoice ? { invoice_id: s.id } : { incoming_document_id: s.id })
  }

  async function find() {
    const q = query.trim()
    if (!q) return
    try {
      if (incoming) {
        const list = await listInvoices(token, { status: 'issued', q })
        setFound(list.filter(i => i.settlement && i.settlement.balance_minor > 0).slice(0, 8).map(i => ({
          kind: MATCH_KIND.invoice, id: i.id, label: i.number, party: i.bill_to?.name ?? '', open_minor: i.settlement!.balance_minor,
        })))
      } else {
        const list = await listIncoming(token, { status: 'booked', q })
        setFound(list.filter(d => d.settlement && d.settlement.balance_minor > 0).slice(0, 8).map(d => ({
          kind: 'incoming' as const, id: d.id, label: d.reference || '—', party: d.supplier_name ?? '', open_minor: d.settlement!.balance_minor,
        })))
      }
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.failed'))
    }
  }

  async function showPayout(id: string) {
    setProvider(id)
    setPayout(null)
    try {
      const p = await getPayout(token, transactionId, id)
      setPayout(p)
      setFee(amountText(p.fee_minor))
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.failed'))
    }
  }

  // The fee typed in, in cents; null while it is still the estimate (or
  // unreadable, which the button refuses).
  const feeChanged = payout !== null && fee.trim() !== amountText(payout.fee_minor)
  const parsedFee = feeChanged ? parseMinor(fee.trim() === '' ? '0' : fee) : null
  const feeInvalid = feeChanged && (parsedFee === null || parsedFee < 0)
  const typedFee = feeChanged && !feeInvalid ? parsedFee : null
  const shownFee = typedFee ?? payout?.fee_minor ?? 0
  const net = tx?.amount_minor ?? 0

  // Books the payout: the net moves from the provider account, and the fee
  // it kept goes off its balance onto the payment fees account.
  async function bookAsPayout() {
    if (!payout || feeInvalid) return
    await act(async () => (await bookPayout(token, transactionId, { provider_account_id: provider, fee_minor: typedFee })).matches)
  }

  // Keys work wherever the focus is, except while typing in a field.
  const keys = useRef<(e: globalThis.KeyboardEvent) => void>(() => {})
  const docs = sugg?.documents ?? []
  const best = docs[0]?.best ? docs[0] : null
  const others = best ? docs.slice(1) : []
  const shown = best && !showOthers ? [best] : docs

  keys.current = (e: globalThis.KeyboardEvent) => {
    const target = e.target as HTMLElement | null
    if (target && ['INPUT', 'SELECT', 'TEXTAREA'].includes(target.tagName)) {
      if (e.key === 'Escape') target.blur()
      return
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose(); return }
    if (e.key === 'n' && onNext) { e.preventDefault(); e.stopPropagation(); onNext(); return }
    const n = Number(e.key)
    const docs = shown
    if (n >= 1 && n <= 9 && docs[n - 1] && open !== 0 && !busy) {
      e.preventDefault()
      e.stopPropagation()
      takeSuggestion(docs[n - 1])
    }
  }
  useEffect(() => {
    const on = (e: globalThis.KeyboardEvent) => keys.current(e)
    // Capture: the panel is on top, so its keys come before the app's own.
    window.addEventListener('keydown', on, true)
    return () => window.removeEventListener('keydown', on, true)
  }, [])

  const rule = sugg?.rule
  const otherAccounts = accounts.filter(a => a.id !== tx?.account_id && a.active)

  return (
    <div className="fixed inset-0 z-40 flex justify-end" role="dialog" aria-modal="true" aria-label={t('match.title')}>
      <div className="absolute inset-0 bg-black/20 dark:bg-black/50" onClick={onClose} />
      <div ref={ref} tabIndex={-1}
        className="relative w-full max-w-lg h-full bg-raised border-l border-line shadow-2xl overflow-auto outline-none">
        <div className="sticky top-0 z-10 flex items-start gap-3 px-5 py-3 border-b border-line bg-sunken">
          <div className="min-w-0 flex-1">
            <h2 className="text-sm font-semibold text-ink">{t('match.title')}</h2>
            {tx && (
              <p className="text-xs text-ink-3 truncate">
                {formatDate(tx.booking_date)} · {tx.counterparty_name || '—'}
              </p>
            )}
          </div>
          {onNext && (
            <button type="button" onClick={onNext} className={secondary} title={t('match.nextHint')}>
              {t('match.next')} <ArrowRight size={13} />
            </button>
          )}
          <button type="button" onClick={onClose} aria-label={t('match.close')} className="p-1.5 text-ink-4 hover:text-ink"><X size={15} /></button>
        </div>

        {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
        {!tx && !error && <p className="px-5 py-6 text-xs text-ink-4">{t('match.loading')}</p>}

        {tx && (
          <div className="px-5 py-4 space-y-5">
            <div className="flex items-end justify-between gap-3">
              <div className="min-w-0">
                {tx.description && <p className="text-xs text-ink-2 break-words">{tx.description}</p>}
                {tx.counterparty_iban && <p className="text-2xs text-ink-4 font-mono">{tx.counterparty_iban}</p>}
              </div>
              <div className="text-right shrink-0">
                <Money minor={tx.amount_minor} currency={tx.currency}
                  className={clsx('block text-base font-semibold tabular-nums', incoming ? 'text-success' : 'text-ink')} />
                <StateBadge state={tx.state} />
                {tx.state === 'partly' && (
                  <span className="block text-2xs text-ink-4">{t('match.openLeft')} <Money minor={open} currency={tx.currency} /></span>
                )}
              </div>
            </div>

            {(matches.payments.length > 0 || matches.allocations.length > 0) && (
              <section aria-label={t('match.matched')}>
                <h3 className={h2}>{t('match.matched')}</h3>
                <ul className="divide-y divide-line/60 rounded-lg border border-line">
                  {matches.payments.map(p => (
                    <li key={p.payment_id} className="flex items-center gap-2 px-3 py-2 text-xs">
                      <EntityLink type={matchEntity(p.kind)} id={p.target_id} className="text-accent hover:underline truncate">
                        {t(`match.kind.${p.kind}`)} {p.label || '—'}
                      </EntityLink>
                      {p.via !== 'manual' && <span className="text-2xs text-ink-4">{t(`match.via.${p.via}`)}</span>}
                      <Money minor={p.amount_minor} currency={tx.currency} className="ml-auto tabular-nums text-ink-2" />
                      <button type="button" disabled={busy} onClick={() => { void act(() => unlinkPayment(token, transactionId, p.payment_id)) }}
                        aria-label={t('match.undo')} title={t('match.undo')} className="p-1 text-ink-4 hover:text-danger"><Undo2 size={12} /></button>
                    </li>
                  ))}
                  {matches.allocations.map(a => (
                    <li key={a.id} className="flex items-center gap-2 px-3 py-2 text-xs">
                      <span className="text-ink-2 truncate">
                        {a.counter_account_id ? t('match.transferWith', { name: accountName(a.counter_account_id) }) : ledgerName(a.ledger_account_id)}
                        {a.note && <span className="text-ink-4"> · {a.note}</span>}
                      </span>
                      {a.via !== 'manual' && <span className="text-2xs text-ink-4">{t(`match.via.${a.via}`)}</span>}
                      <Money minor={a.amount_minor} currency={tx.currency} className="ml-auto tabular-nums text-ink-2" />
                      <button type="button" disabled={busy} onClick={() => { void act(() => unlinkAllocation(token, transactionId, a.id)) }}
                        aria-label={t('match.undo')} title={t('match.undo')} className="p-1 text-ink-4 hover:text-danger"><Undo2 size={12} /></button>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            {open !== 0 && (
              <>
                {(sugg?.batches ?? []).length > 0 && (
                  <section aria-label={t('match.batch.title')} className="space-y-1.5">
                    <h3 className={h2}>{t('match.batch.title')}</h3>
                    {sugg!.batches.map(b => (
                      <div key={b.id} className="flex items-center gap-2 rounded-lg border border-accent/30 bg-accent/5 px-3 py-2">
                        <p className="text-xs text-ink-2 flex-1">
                          {t('match.batch.text', { date: formatDate(b.execution_date), count: b.items.filter(it => it.paid_minor < it.amount_minor).length })}
                        </p>
                        <Money minor={b.open_minor} currency={tx.currency} className="text-xs tabular-nums text-ink-2" />
                        <button type="button" disabled={busy} className={primary}
                          onClick={() => { void act(() => matchBatch(token, transactionId, b.id)) }}>{t('match.batch.match')}</button>
                      </div>
                    ))}
                  </section>
                )}
                <section aria-label={t('match.suggestions')}>
                  <h3 className={h2}>{incoming ? t('match.likelyInvoices') : t('match.likelyDocuments')}</h3>
                  <BookedOnNote bookedOn={matches.booked_on} className="mb-1.5" />
                  {docs.length === 0
                    ? <p className="text-xs text-ink-4">{t('match.noSuggestions')}</p>
                    : (
                      <ul className="space-y-1.5">
                        {shown.map((s, i) => (
                          <li key={s.id} className={clsx('flex items-center gap-2 rounded-lg border px-3 py-2',
                            s.best ? 'border-accent/40 bg-accent/5' : 'border-line')}>
                            <kbd className="text-2xs text-ink-4 border border-line rounded px-1">{i + 1}</kbd>
                            <div className="min-w-0 flex-1">
                              <p className="text-xs text-ink truncate">
                                {s.best && <span className="mr-1 rounded bg-accent text-white px-1.5 text-2xs font-medium">{t('match.best')}</span>}
                                {s.refund && <span className="mr-1 rounded bg-warning/10 text-warning px-1.5 text-2xs">{t('match.refund')}</span>}
                                <EntityLink type={matchEntity(s.kind)} id={s.id} className="hover:underline">{s.number || s.reference || '—'}</EntityLink>
                                {' '}<span className="text-ink-4">· {s.party_name}</span>
                              </p>
                              <p className="flex flex-wrap gap-1 mt-0.5">
                                {s.reasons.map(r => <span key={r} className="rounded bg-accent/10 text-accent px-1.5 text-2xs">{t(`match.reason.${r}`)}</span>)}
                              </p>
                            </div>
                            <Money minor={s.open_minor} currency={s.currency} className="text-xs tabular-nums text-ink-2" />
                            <button type="button" disabled={busy} onClick={() => takeSuggestion(s)} className={s.best || !best ? primary : secondary}>{t('match.take')}</button>
                          </li>
                        ))}
                      </ul>
                    )}
                  {others.length > 0 && (
                    <button type="button" aria-expanded={showOthers} onClick={() => setShowOthers(v => !v)}
                      className="mt-1.5 text-2xs text-ink-3 hover:text-ink">
                      {showOthers ? t('match.othersHide') : t('match.others', { count: others.length })}
                    </button>
                  )}
                  <form className="mt-2 flex gap-2" onSubmit={e => { e.preventDefault(); void find() }}>
                    <input value={query} onChange={e => setQuery(e.target.value)} className={input}
                      aria-label={incoming ? t('match.findInvoice') : t('match.findDocument')}
                      placeholder={incoming ? t('match.findInvoice') : t('match.findDocument')} />
                    <button type="submit" className={secondary} aria-label={t('match.find')}><Search size={13} /></button>
                  </form>
                  {found && (found.length === 0
                    ? <p className="mt-1 text-xs text-ink-4">{t('match.nothingFound')}</p>
                    : (
                      <ul className="mt-1.5 space-y-1">
                        {found.map(f => (
                          <li key={f.id} className="flex items-center gap-2 text-xs">
                            <span className="truncate text-ink"><EntityLink type={matchEntity(f.kind)} id={f.id} className="hover:underline">{f.label}</EntityLink> <span className="text-ink-4">· {f.party}</span></span>
                            <Money minor={f.open_minor} currency={tx.currency} className="ml-auto tabular-nums text-ink-2" />
                            <button type="button" disabled={busy} onClick={() => takeSuggestion(f)} className={secondary}>{t('match.take')}</button>
                          </li>
                        ))}
                      </ul>
                    ))}
                </section>

                {rule && (
                  <section aria-label={t('match.ruleFits')} className="rounded-lg border border-accent/30 bg-accent/5 px-3 py-2 flex items-center gap-2">
                    <p className="text-xs text-ink-2 flex-1">
                      {t('match.ruleFitsText', {
                        name: rule.name,
                        target: rule.counter_account_id ? t('match.transferWith', { name: accountName(rule.counter_account_id) }) : ledgerName(rule.ledger_account_id),
                      })}
                    </p>
                    <button type="button" disabled={busy} className={primary} onClick={() => {
                      void link(rule.counter_account_id ? { counter_account_id: rule.counter_account_id } : { ledger_account_id: rule.ledger_account_id ?? undefined })
                    }}>{t('match.apply')}</button>
                  </section>
                )}

                <section aria-label={t('match.book')} className="space-y-2">
                  <h3 className={h2}>{t('match.book')}</h3>
                  <div className="grid grid-cols-[1fr_7rem] gap-2">
                    <select value={category} onChange={e => { setCategory(e.target.value); if (e.target.value) setCounter('') }}
                      aria-label={t('match.category')} className={input}>
                      <option value="">{t('match.chooseCategory')}</option>
                      {categories.map(c => (
                        <option key={c.id} value={c.id}>{c.code} {c.name}{usedBefore.has(c.id) ? ` · ${t('match.usedBefore')}` : ''}</option>
                      ))}
                    </select>
                    <input value={amount} inputMode="decimal" onChange={e => setAmount(e.target.value)} aria-label={t('match.amount')}
                      className={`${input} text-right`} />
                  </div>
                  <select value={counter} onChange={e => { setCounter(e.target.value); if (e.target.value) setCategory('') }}
                    aria-label={t('match.transfer')} className={input}>
                    <option value="">{t('match.chooseAccount')}</option>
                    {otherAccounts.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
                  </select>
                  <div className="flex gap-2">
                    <input value={note} onChange={e => setNote(e.target.value)} aria-label={t('match.note')} placeholder={t('match.note')} className={input} />
                    <button type="button" disabled={busy || (!category && !counter)} className={primary} onClick={() => {
                      void link({ ledger_account_id: category || undefined, counter_account_id: counter || undefined, amount_minor: typedAmount(), note })
                    }}>{t('match.bookButton')}</button>
                  </div>
                </section>

                {incoming && (sugg?.providers ?? []).length > 0 && (
                  <section aria-label={t('match.payout.title')} className="space-y-2">
                    <h3 className={h2}>{t('match.payout.title')}</h3>
                    <div className="flex flex-wrap gap-2">
                      {sugg!.providers.map(p => (
                        <button key={p.id} type="button" onClick={() => { void showPayout(p.id) }}
                          className={clsx(secondary, provider === p.id && 'ring-1 ring-accent')}>{p.name}</button>
                      ))}
                    </div>
                    {payout && (
                      <div className="rounded-lg border border-line p-3 space-y-2 text-xs">
                        <p className="text-ink-3">
                          {payout.from
                            ? t('match.payout.window', { from: formatDate(payout.from), to: formatDate(payout.to) })
                            : t('match.payout.windowFirst', { to: formatDate(payout.to) })}
                        </p>
                        {payout.orders.length === 0
                          ? (
                            <p className="text-ink-4">
                              {t('match.payout.noOrders')}{' '}
                              <Link to={PAYMENT_METHODS_PATH} className="text-accent hover:underline">{t('match.payout.setMethods')}</Link>
                            </p>
                          )
                          : (
                            <ul className="max-h-40 overflow-auto space-y-0.5">
                              {payout.orders.map(o => (
                                <li key={o.order_id} className="flex gap-2">
                                  <EntityLink type="order" id={o.order_id} className="text-accent hover:underline">{o.number || o.order_id.slice(0, 8)}</EntityLink>
                                  <span className="text-ink-4">{formatDate(o.paid_at)}</span>
                                  <Money minor={o.total_minor} currency={o.currency} className="ml-auto tabular-nums" />
                                </li>
                              ))}
                            </ul>
                          )}
                        <dl className="grid grid-cols-[1fr_auto] items-center gap-x-4 gap-y-1">
                          <dt className="text-ink-4">{t('match.payout.gross')}</dt>
                          <dd className="text-right tabular-nums"><Money minor={net + shownFee} currency={tx.currency} /></dd>
                          <dt><label htmlFor="payout-fee" className="text-ink-4">{t('match.payout.fee')}</label></dt>
                          <dd className="text-right">
                            <input id="payout-fee" value={fee} onChange={e => setFee(e.target.value)} inputMode="decimal"
                              aria-invalid={feeInvalid || undefined} className={`${input} w-28 text-right tabular-nums`} />
                          </dd>
                          <dt className="text-ink-4">{t('match.payout.net')}</dt>
                          <dd className="text-right tabular-nums font-medium"><Money minor={net} currency={tx.currency} /></dd>
                        </dl>
                        <p className="text-ink-4">
                          {typedFee !== null
                            ? t('match.payout.detailTyped')
                            : payout.fee_detail === 'estimated' ? t('match.payout.detailEstimated') : t('match.payout.detailUnknown')}
                        </p>
                        <button type="button" disabled={busy || feeInvalid} className={primary} onClick={() => { void bookAsPayout() }}>
                          {t('match.payout.book')}
                        </button>
                      </div>
                    )}
                  </section>
                )}
              </>
            )}
            <p className="text-2xs text-ink-4">{t('match.keys')}</p>
          </div>
        )}
      </div>
    </div>
  )
}
