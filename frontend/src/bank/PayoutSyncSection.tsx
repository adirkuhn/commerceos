import { useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { RefreshCw } from 'lucide-react'
import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import { AuthContext } from '../auth/authContextObject'
import { actionRules } from '../auth/actionRules'
import { useCanWrite } from '../auth/useCanWrite'
import { useDateFormat } from '../format/DateFormatProvider'
import { listConnections } from '../integrations/api/connections'
import type { Connection } from '../integrations/types'
import { deletePayoutSync, getPayoutSync, listPayouts, runPayoutSync, setPayoutSync } from './api'
import type { PayoutSync } from './types'
import { input, label, primary, secondary } from './ui'

// Providers whose payout reports are read automatically, with the
// connection provider each needs (#329, Revolut #412).
const SYNCED: Record<string, string> = { stripe: 'stripe', revolut: 'revolut' }

// dayAfter is the ISO day after day (YYYY-MM-DD).
export const dayAfter = (day: string) => {
  const d = new Date(`${day}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + 1)
  return d.toISOString().slice(0, 10)
}

// errorText is a sync's recorded failure in the admin's language.
const errorText = (code: string) => i18next.exists(`errors:${code}`) ? i18next.t(`errors:${code}` as 'errors:INTERNAL') : code

// PayoutSyncSection: a provider account reads its payout reports through
// the shop's connection to the provider, from a day the shop picks, every
// day; the reports are read as an uploaded one is.
export function PayoutSyncSection({ token, accountId, provider, onSynced }: {
  token: string
  accountId: string
  provider: string
  onSynced: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate, formatDateTime } = useDateFormat()
  const [sync, setSync] = useState<PayoutSync | null | undefined>(undefined)
  const [conns, setConns] = useState<Connection[]>([])
  const [connectionId, setConnectionId] = useState('')
  const [from, setFrom] = useState('')
  // afterLast: the form starts the day after the last payout imported.
  const [afterLast, setAfterLast] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const wanted = SYNCED[provider]
  const providerName = t(`provider.${provider}` as 'provider.stripe')

  useEffect(() => {
    if (!wanted) return
    let live = true
    Promise.all([getPayoutSync(token, accountId), listConnections(token), listPayouts(token, accountId, { page: 1, per_page: 1 })])
      .then(([s, cs, last]) => {
        if (!live) return
        const mine = cs.filter(c => c.provider === wanted)
        const lastDay = last.data[0]?.paid_on
        setSync(s)
        setConns(mine)
        setConnectionId(s?.connection_id ?? mine[0]?.id ?? '')
        setFrom(s?.sync_from ?? (lastDay ? dayAfter(lastDay) : ''))
        setAfterLast(!s && !!lastDay)
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('payoutSync.loadFailed')) })
    return () => { live = false }
  }, [token, accountId, wanted, t])

  if (!wanted || sync === undefined) return error ? <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p> : null

  const act = async (fn: () => Promise<PayoutSync | void>, synced = false) => {
    setBusy(true)
    setError('')
    try {
      const out = await fn()
      setSync(out ?? null)
      if (synced) onSynced()
    } catch (e) {
      setError(apiErrorText(e) ?? t('payoutSync.failed'))
    } finally {
      setBusy(false)
    }
  }
  const connName = (c: Connection, i: number) => `${providerName}${conns.length > 1 ? ` ${c.store_url || i + 1}` : ''}`
  const current = conns.findIndex(c => c.id === sync?.connection_id)

  return <MayWrite>{can => (
    <section aria-labelledby="payout-sync-heading" className="border-b border-line px-5 py-2.5">
      <h2 id="payout-sync-heading" className="pb-1.5 text-2xs font-semibold text-ink-4 caps-label">{t('payoutSync.heading')}</h2>
      {sync ? (
        <div className="flex flex-wrap items-center gap-3 text-xs text-ink-2">
          <p>
            {t('payoutSync.on', { connection: current >= 0 ? connName(conns[current], current) : providerName, from: formatDate(sync.sync_from) })}{' '}
            {sync.pending ? t('payoutSync.pending')
              : sync.last_synced_at && sync.synced_to ? t('payoutSync.last', { at: formatDateTime(sync.last_synced_at), to: formatDate(sync.synced_to) })
              : t('payoutSync.never')}
            {sync.behind && <> {t('payoutSync.behind')}</>}
          </p>
          {sync.last_error_code && (
            <p role="status" className="w-full text-danger">
              {errorText(sync.last_error_code)}
              {sync.next_attempt_at && <> {t('payoutSync.retry', { at: formatDateTime(sync.next_attempt_at) })}</>}
            </p>
          )}
          {can && (
            <div className="ml-auto flex gap-2">
              <button type="button" disabled={busy} onClick={() => { void act(() => runPayoutSync(token, accountId), true) }} className={secondary}>
                <RefreshCw size={13} /> {t('payoutSync.run')}
              </button>
              <button type="button" disabled={busy} onClick={() => { void act(() => deletePayoutSync(token, accountId)) }} className={secondary}>
                {t('payoutSync.stop')}
              </button>
            </div>
          )}
        </div>
      ) : conns.length === 0 ? (
        <p className="text-xs text-ink-4">{t('payoutSync.noConnection', { provider: providerName })}</p>
      ) : can ? (
        <form className="flex flex-wrap items-end gap-3" onSubmit={e => { e.preventDefault(); void act(() => setPayoutSync(token, accountId, connectionId, from)) }}>
          <p className="w-full text-xs text-ink-4">{t('payoutSync.hint')}{afterLast && <> {t('payoutSync.afterLast')}</>}</p>
          {conns.length > 1 && (
            <div>
              <label htmlFor="payout-sync-connection" className={label}>{t('payoutSync.connection')}</label>
              <select id="payout-sync-connection" value={connectionId} onChange={e => setConnectionId(e.target.value)} className={input}>
                {conns.map((c, i) => <option key={c.id} value={c.id}>{connName(c, i)}</option>)}
              </select>
            </div>
          )}
          <div>
            <label htmlFor="payout-sync-from" className={label}>{t('payoutSync.from')}</label>
            <input id="payout-sync-from" type="date" required value={from} onChange={e => setFrom(e.target.value)} className={input} />
          </div>
          <button type="submit" disabled={busy || !from || !connectionId} className={primary}>{t('payoutSync.start')}</button>
        </form>
      ) : (
        <p className="text-xs text-ink-4">{t('payoutSync.off')}</p>
      )}
      {error && <p role="alert" className="pt-1.5 text-xs text-danger">{error}</p>}
    </section>
  )}</MayWrite>
}

// MayWrite tells whether the user's rules allow the sync's writes; outside
// a signed-in session (pieces rendered on their own) they are not offered.
function MayWrite({ children }: { children: (can: boolean) => ReactNode }) {
  return useContext(AuthContext) ? <Guarded>{children}</Guarded> : <>{children(false)}</>
}

function Guarded({ children }: { children: (can: boolean) => ReactNode }) {
  return <>{children(useCanWrite(actionRules('bank.payoutSync')))}</>
}
