import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { ArrowLeft, KeyRound, Landmark, Link2, RefreshCw, Trash2, Unlink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import {
  chooseConnectionAccounts, connectKey, deleteConnection, generateSigningKey, listAccounts, listConnectableBanks, listConnections, removeSigningKey,
  replaceKey, startConsent, syncConnection, unlinkConnectionAccount,
} from './api'
import { RevolutSigningKey } from './RevolutSigningKey'
import type { BankAccount, BankConnection, BankConnectionOffer, ConnectableBank, ConnectionAvailability, BankConnectionStatus } from './types'
import { errorCodeText, input, label, primary, secondary } from './ui'

// Countries a PSD2 consent is most often given in; the bank list is the
// provider's for the chosen one.
export const CONSENT_COUNTRIES = ['NL', 'BE', 'DE', 'FR', 'ES', 'IT', 'PT', 'AT', 'IE', 'LU', 'FI', 'DK', 'SE', 'NO', 'PL']

// Where an owner or admin switches connections on and sets up Enable Banking.
const BANK_SETTINGS_PATH = '/settings/bank-connections'

const STATUS_TONE: Record<BankConnectionStatus, string> = {
  linked: 'bg-success/10 text-success',
  choose_accounts: 'bg-accent/10 text-accent',
  no_accounts: 'bg-sunken text-ink-3',
  pending: 'bg-sunken text-ink-3',
  failing: 'bg-warning/10 text-warning',
  expired: 'bg-danger/10 text-danger',
}

// Live bank connections (/bank/connections): a consent given at the bank
// (Enable Banking, PSD2) or a Revolut Business API key, with a signing key
// made here when Revolut wants the requests signed. Transactions
// come in once a day and are matched like an imported statement. An owner
// or admin switches this on in Settings > Bank connections; while it is
// off only that is said, with the way there.
export function BankConnections({ token, onBack, notice }: { token: string; onBack: () => void; notice?: string }) {
  const { t } = useTranslation('bank')
  const { formatDate, formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [availability, setAvailability] = useState<ConnectionAvailability | null>(null)
  const [connections, setConnections] = useState<BankConnection[]>([])
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [error, setError] = useState('')
  const [message, setMessage] = useState(notice ?? '')
  const [busy, setBusy] = useState('')
  const [reload, setReload] = useState(0)
  const [keyFor, setKeyFor] = useState<string | 'new' | null>(null)

  useEffect(() => {
    let live = true
    listConnections(token)
      .then(r => { if (live) { setAvailability(r.availability); setConnections(r.connections) } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('connections.loadFailed')) })
    listAccounts(token).then(a => { if (live) setAccounts(a) }).catch(() => { if (live) setAccounts([]) })
    return () => { live = false }
  }, [token, reload, t])

  const accountName = (id: string) => accounts.find(a => a.id === id)?.name ?? '—'

  async function act(id: string, fn: () => Promise<void>) {
    setBusy(id)
    setError('')
    setMessage('')
    try {
      await fn()
      setReload(n => n + 1)
    } catch (e) {
      setError(apiErrorText(e) ?? t('connections.failed'))
    } finally {
      setBusy('')
    }
  }

  const sync = (c: BankConnection) => act(c.id, async () => {
    const r = await syncConnection(token, c.id)
    setMessage(r.adopted > 0
      ? t('connections.syncedAdopted', { added: r.added, skipped: r.skipped, adopted: r.adopted })
      : t('connections.synced', { added: r.added, skipped: r.skipped }))
  })

  const reconnect = (c: BankConnection) => {
    if (c.provider === 'revolut') { setKeyFor(c.id); return }
    void act(c.id, async () => { window.location.assign(await startConsent(token, c.country, c.bank_name, c.id)) })
  }

  // A Revolut key made with a signing key: the key pair is made here
  // first, its public key goes into Revolut, then the API key comes back.
  const startSigned = () => act('new', async () => { await generateSigningKey(token) })

  async function newSigningKey(c: BankConnection) {
    if (c.signing_public_key && !(await confirm({ title: t('connections.signing.confirmReplace'), message: t('connections.signing.confirmReplaceText'),
      confirmLabel: t('connections.signing.replace') }))) return
    await act(c.id, async () => { await generateSigningKey(token, c.id) })
  }

  async function dropSigningKey(c: BankConnection) {
    if (!(await confirm({ title: t('connections.signing.confirmRemove'), message: t('connections.signing.confirmRemoveText'),
      confirmLabel: t('connections.signing.remove'), destructive: true }))) return
    await act(c.id, async () => { await removeSigningKey(token, c.id) })
  }

  const statusText = (c: BankConnection) =>
    c.provider === 'revolut' && c.status === 'pending' ? t('connections.status.pending_key') : t(`connections.status.${c.status}`)

  async function remove(c: BankConnection) {
    if (!(await confirm({ title: t('connections.confirmDelete', { bank: c.bank_name }), message: t('connections.confirmDeleteText'),
      confirmLabel: t('connections.disconnect'), destructive: true }))) return
    await act(c.id, () => deleteConnection(token, c.id))
  }

  async function unlink(c: BankConnection, accountId: string) {
    if (!(await confirm({ title: t('connections.confirmUnlink', { account: accountName(accountId) }), confirmLabel: t('connections.unlink') }))) return
    await act(c.id, () => unlinkConnectionAccount(token, c.id, accountId))
  }

  return (
    <div className="flex flex-col h-full overflow-auto">
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('account.back')}
        </button>
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('connections.heading')}</h1>
          <p className="text-xs text-ink-4">{t('connections.intro')}</p>
        </div>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {message && <p role="status" className="px-5 py-2 text-xs text-success">{message}</p>}

      {availability && !availability.enabled && (
        <div className="m-5 rounded-lg border border-line bg-raised p-4 text-xs text-ink-3">
          <p className="font-medium text-ink">{t('connections.offTitle')}</p>
          <p className="mt-1">{t('connections.offText')}</p>
          <Link to={BANK_SETTINGS_PATH} className="mt-2 inline-block text-accent hover:underline">{t('connections.openSettings')}</Link>
        </div>
      )}

      {availability?.enabled && (
        <div className="grid gap-4 p-5 md:grid-cols-2">
          {availability.enable_banking ? <ConsentCard token={token} onError={setError} /> : (
            <section className="rounded-lg border border-line bg-raised p-4 text-xs text-ink-3">
              <h2 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Landmark size={13} /> {t('connections.consentTitle')}</h2>
              <p className="mt-1">{t('connections.ebNotSetUp')}</p>
              <Link to={BANK_SETTINGS_PATH} className="mt-2 inline-block text-accent hover:underline">{t('connections.openSettings')}</Link>
            </section>
          )}
          {availability.revolut && (
            <section className="rounded-lg border border-line bg-raised p-4">
              <h2 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><KeyRound size={13} /> {t('connections.revolutTitle')}</h2>
              <p className="mt-1 text-xs text-ink-4">{t('connections.revolutText')}</p>
              <div className="mt-3 flex flex-wrap gap-2">
                <button type="button" onClick={() => setKeyFor('new')} className={secondary}>{t('connections.pasteKey')}</button>
                <button type="button" disabled={busy === 'new'} onClick={() => { void startSigned() }} className={secondary}>{t('connections.makeSigningKey')}</button>
              </div>
              <p className="mt-2 text-2xs text-ink-4">{t('connections.signingHint')}</p>
            </section>
          )}
        </div>
      )}

      {keyFor && (
        <KeyForm onClose={() => setKeyFor(null)} onSubmit={async key => {
          if (keyFor === 'new') await connectKey(token, key)
          else await replaceKey(token, keyFor, key)
          setKeyFor(null)
          setMessage(t('connections.connected'))
          setReload(n => n + 1)
        }} />
      )}

      {connections.length > 0 && (
        <ul className="mx-5 mb-5 divide-y divide-line/60 rounded-lg border border-line bg-raised">
          {connections.map(c => (
            <li key={c.id} className="px-4 py-3 text-xs" data-testid="bank-connection">
              <div className="flex flex-wrap items-center gap-2">
                <Landmark size={14} className="text-ink-4" />
                <span className="font-medium text-ink">{c.bank_name}</span>
                <span className={`rounded-full px-2 py-0.5 text-2xs font-medium ${STATUS_TONE[c.status]}`}>{statusText(c)}</span>
                <div className="ml-auto flex flex-wrap gap-2">
                  {availability?.enabled && (c.status === 'linked' || c.status === 'failing') && (
                    <button type="button" disabled={busy === c.id} onClick={() => { void sync(c) }} className={secondary}>
                      <RefreshCw size={12} /> {t('connections.syncNow')}
                    </button>
                  )}
                  {availability?.enabled && (
                    <button type="button" disabled={busy === c.id} onClick={() => reconnect(c)} className={secondary}>
                      <Link2 size={12} /> {t('connections.reconnect')}
                    </button>
                  )}
                  <button type="button" disabled={busy === c.id} onClick={() => { void remove(c) }} className={secondary}>
                    <Trash2 size={12} /> {t('connections.disconnect')}
                  </button>
                </div>
              </div>
              <p className="mt-1 text-ink-4">
                {c.valid_until && <>{t('connections.validUntil', { date: formatDate(c.valid_until) })} · </>}
                {c.last_synced_at ? t('connections.lastSync', { when: formatDateTime(c.last_synced_at) }) : t('connections.neverSynced')}
              </p>
              {c.last_error_code && (
                <p className="mt-1 text-danger">
                  {errorCodeText(c.last_error_code)}
                  {c.next_attempt_at && <> {t('connections.nextTry', { when: formatDateTime(c.next_attempt_at) })}</>}
                </p>
              )}
              {c.provider === 'revolut' && availability?.enabled && (
                <RevolutSigningKey connection={c} busy={busy === c.id} onPasteKey={() => setKeyFor(c.id)}
                  onReplace={() => { void newSigningKey(c) }} onRemove={() => { void dropSigningKey(c) }} />
              )}
              {c.offers.length > 0 && (
                <ChooseAccounts offers={c.offers} busy={busy === c.id}
                  onChoose={(ids, startAfter) => act(c.id, async () => {
                    await chooseConnectionAccounts(token, c.id, ids, startAfter)
                    setMessage(t('connections.choose.done', { count: ids.length }))
                  })} />
              )}
              {c.accounts.length > 0 && (
                <ul className="mt-2 flex flex-wrap gap-2">
                  {c.accounts.map(a => (
                    <li key={a.account_id} className="flex items-center gap-1 rounded-md border border-line px-2 py-1">
                      <span className="text-ink-2">{accountName(a.account_id)}</span>
                      <button type="button" onClick={() => { void unlink(c, a.account_id) }} aria-label={t('connections.unlinkAccount', { account: accountName(a.account_id) })}
                        className="text-ink-4 hover:text-danger"><Unlink size={11} /></button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ul>
      )}
      {availability?.enabled && connections.length === 0 && <p className="px-5 pb-8 text-center text-xs text-ink-3">{t('connections.empty')}</p>}
    </div>
  )
}

// ChooseAccounts lists the accounts a bank gave access to: only the ones
// ticked are read; the others are left alone.
// An account the shop already holds transactions in (from a bookkeeping
// import, a statement file or by hand) says so, with the part of a first
// reading's period it overlaps, and the reading can start the day after
// its last transaction instead.
function ChooseAccounts({ offers, busy, onChoose }: {
  offers: BankConnectionOffer[]
  busy: boolean
  onChoose: (ids: string[], startAfterExisting: boolean) => Promise<void>
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [ticked, setTicked] = useState<Set<string>>(new Set())
  const [startAfter, setStartAfter] = useState(true)
  const overlapping = offers.some(o => ticked.has(o.external_id) && o.existing?.overlap_from)
  const toggle = (id: string) => setTicked(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })
  return (
    <fieldset className="mt-2 rounded-md border border-line p-3">
      <legend className="px-1 text-xs font-medium text-ink">{t('connections.choose.title')}</legend>
      <p className="text-ink-4">{t('connections.choose.text')}</p>
      <ul className="mt-2 space-y-1">
        {offers.map(o => (
          <li key={o.external_id}>
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={ticked.has(o.external_id)} onChange={() => toggle(o.external_id)} />
              <span className="text-ink-2">{o.name || t('connections.choose.unnamed', { currency: o.currency })}</span>
              {o.iban && <span className="font-mono text-ink-4">{o.iban}</span>}
              {o.currency && <span className="text-ink-4">{o.currency}</span>}
            </label>
            {o.existing && (
              <p className="ml-6 mt-0.5 text-2xs text-warning" data-testid="offer-overlap">
                {t('connections.choose.existing', { account: o.existing.account_name, count: o.existing.transactions,
                  first: formatDate(o.existing.first_booking), last: formatDate(o.existing.last_booking) })}
                {o.existing.overlap_from && o.existing.overlap_to && <> {t('connections.choose.overlap', {
                  from: formatDate(o.existing.overlap_from), to: formatDate(o.existing.overlap_to) })}</>}
              </p>
            )}
          </li>
        ))}
      </ul>
      {overlapping && (
        <label className="mt-2 flex items-start gap-2">
          <input type="checkbox" checked={startAfter} onChange={e => setStartAfter(e.target.checked)} className="mt-0.5" />
          <span>
            <span className="text-ink-2">{t('connections.choose.startAfter')}</span>
            <span className="block text-2xs text-ink-4">{t('connections.choose.startAfterHint')}</span>
          </span>
        </label>
      )}
      <button type="button" disabled={busy} onClick={() => { void onChoose(offers.filter(o => ticked.has(o.external_id)).map(o => o.external_id), overlapping && startAfter) }}
        className={`${primary} mt-3`}>
        {ticked.size === 0 ? t('connections.choose.none') : t('connections.choose.submit')}
      </button>
    </fieldset>
  )
}

// ConsentCard picks the country and the bank, then sends the user to the
// bank to give access.
function ConsentCard({ token, onError }: { token: string; onError: (msg: string) => void }) {
  const { t } = useTranslation('bank')
  const [country, setCountry] = useState('NL')
  const [banks, setBanks] = useState<ConnectableBank[] | null>(null)
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let live = true
    setBanks(null)
    setChosen('')
    listConnectableBanks(token, country)
      .then(b => { if (live) setBanks(b) })
      .catch(e => { if (live) { setBanks([]); onError(apiErrorText(e) ?? t('connections.failed')) } })
    return () => { live = false }
  }, [token, country, t, onError])

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (banks ?? []).filter(b => !q || b.name.toLowerCase().includes(q)).slice(0, 50)
  }, [banks, query])

  async function connect() {
    setBusy(true)
    try {
      window.location.assign(await startConsent(token, country, chosen))
    } catch (e) {
      onError(apiErrorText(e) ?? t('connections.failed'))
      setBusy(false)
    }
  }

  return (
    <section className="rounded-lg border border-line bg-raised p-4">
      <h2 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Landmark size={13} /> {t('connections.consentTitle')}</h2>
      <p className="mt-1 text-xs text-ink-4">{t('connections.consentText')}</p>
      <div className="mt-3 grid grid-cols-[6rem_1fr] gap-2">
        <div>
          <label className={label} htmlFor="consent-country">{t('connections.country')}</label>
          <select id="consent-country" value={country} onChange={e => setCountry(e.target.value)} className={input}>
            {CONSENT_COUNTRIES.map(c => <option key={c} value={c}>{c}</option>)}
          </select>
        </div>
        <div>
          <label className={label} htmlFor="consent-search">{t('connections.bank')}</label>
          <input id="consent-search" value={query} onChange={e => setQuery(e.target.value)} placeholder={t('connections.searchBank')} className={input} />
        </div>
      </div>
      <ul className="mt-2 max-h-48 overflow-auto rounded-md border border-line" role="listbox" aria-label={t('connections.bank')}>
        {banks === null && <li className="px-2 py-1.5 text-xs text-ink-4">{t('connections.loadingBanks')}</li>}
        {shown.map(b => (
          <li key={b.name} role="option" aria-selected={chosen === b.name}>
            <button type="button" onClick={() => setChosen(b.name)}
              className={`w-full px-2 py-1.5 text-left text-xs ${chosen === b.name ? 'bg-accent/10 text-ink' : 'text-ink-2 hover:bg-hover'}`}>
              {b.name}
            </button>
          </li>
        ))}
      </ul>
      <button type="button" disabled={!chosen || busy} onClick={() => { void connect() }} className={`${primary} mt-3`}>
        {t('connections.goToBank')}
      </button>
    </section>
  )
}

function KeyForm({ onClose, onSubmit }: { onClose: () => void; onSubmit: (key: string) => Promise<void> }) {
  const { t } = useTranslation('bank')
  const [key, setKey] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await onSubmit(key)
    } catch (err) {
      setError(apiErrorText(err) ?? t('connections.failed'))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={e => { void submit(e) }} className="mx-5 mb-5 rounded-lg border border-line bg-raised p-4">
      <label className={label} htmlFor="revolut-key">{t('connections.keyLabel')}</label>
      <input id="revolut-key" type="password" autoComplete="off" value={key} onChange={e => setKey(e.target.value)} className={input} />
      <p className="mt-1 text-2xs text-ink-4">{t('connections.keyHint')}</p>
      {error && <p role="alert" className="mt-2 text-xs text-danger">{error}</p>}
      <div className="mt-3 flex gap-2">
        <button type="submit" disabled={!key.trim() || busy} className={primary}>{t('connections.connect')}</button>
        <button type="button" onClick={onClose} className={secondary}>{t('connections.cancel')}</button>
      </div>
    </form>
  )
}
