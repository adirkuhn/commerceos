import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { EntityLink } from '../entities/EntityLink'
import { ArrowLeft } from 'lucide-react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { backdrop, input, label, overlay, panel, primary, secondary } from '../bank/ui'
import type { LedgerAccount } from '../bookkeeping/types'
import { Dialog } from '../components/common/Dialog'
import { useDateFormat } from '../format/DateFormatProvider'
import { Money } from '../format/amountVisibility'
import { parseMinor } from '../invoices/numbers'
import { AccountSelect, accountLabel } from '../journal/AccountSelect'
import { today } from '../journal/lines'
import { AssetForm } from './AssetForm'
import { deleteAsset, disposeAsset, getAsset, restoreAsset, type FixedAssetDetail } from './api'

// AssetPage: one fixed asset -- what it cost and is worth, its schedule
// month by month (written off and posted, or still to come), and what
// can be done with it: change it, record its sale or scrapping (and undo
// that), or delete it.
export function AssetPage({ token, id, accounts, currency, canEdit, onBack }: {
  token: string
  id: string
  accounts: LedgerAccount[]
  currency: string
  canEdit: boolean
  onBack: () => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate, formatMonthYear } = useDateFormat()
  const [asset, setAsset] = useState<FixedAssetDetail | null>(null)
  const [editing, setEditing] = useState(false)
  const [disposing, setDisposing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getAsset(token, id)
      .then(a => { if (live) setAsset(a) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, id, t])

  async function act(run: () => Promise<FixedAssetDetail | void>) {
    setBusy(true)
    setError('')
    try {
      const a = await run()
      if (a) setAsset(a)
    } catch (e) {
      setError(apiErrorText(e) ?? t('assets.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  const remove = () => {
    if (!window.confirm(t('assets.deleteConfirm'))) return
    void act(async () => { await deleteAsset(token, id); onBack() })
  }

  if (!asset) return error ? <p role="alert" className="p-5 text-xs text-danger">{error}</p> : null
  const disposed = !!asset.disposed_on
  const facts: [string, React.ReactNode][] = [
    [t('assets.fact.bought'), formatDate(asset.purchase_date)],
    [t('assets.fact.cost'), <Money minor={asset.cost_minor} currency={currency} />],
    [t('assets.fact.residual'), <Money minor={asset.residual_minor} currency={currency} />],
    [t('assets.fact.life'), t('assets.months', { count: asset.life_months })],
    [t('assets.fact.start'), formatMonthYear(asset.start_month)],
    [t('assets.fact.monthly'), <Money minor={asset.monthly_minor} currency={currency} />],
    [t('assets.fact.accounts'), [asset.asset_account_id, asset.depreciation_account_id, asset.expense_account_id].map(a => accountLabel(accounts, a)).join(' · ')],
  ]

  return (
    <div className="p-5 space-y-5 max-w-5xl" data-testid="asset-page">
      <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
        <ArrowLeft className="w-3.5 h-3.5" /> {t('assets.back')}
      </button>
      <header className="flex flex-wrap items-start gap-3">
        <div className="min-w-0">
          <h1 className="text-base font-semibold text-ink">{asset.name}</h1>
          {asset.description && <p className="text-xs text-ink-3 whitespace-pre-line">{asset.description}</p>}
          {asset.purchase_line && (
            <Link to={`/incoming/${encodeURIComponent(asset.purchase_line.document_id)}`} className="text-xs text-accent hover:underline">
              {t('assets.fromPurchase')}
            </Link>
          )}
        </div>
        {canEdit && !editing && (
          <div className="ml-auto flex flex-wrap gap-2">
            {disposed ? (
              <button type="button" className={secondary} disabled={busy} onClick={() => void act(() => restoreAsset(token, id))}>{t('assets.restore')}</button>
            ) : (
              <>
                <button type="button" className={secondary} disabled={busy} onClick={() => setEditing(true)}>{t('assets.edit')}</button>
                <button type="button" className={secondary} disabled={busy} onClick={() => setDisposing(true)}>{t('assets.dispose')}</button>
              </>
            )}
            <button type="button" className={`${secondary} text-danger`} disabled={busy} onClick={remove}>{t('assets.delete')}</button>
          </div>
        )}
      </header>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {editing ? (
        <AssetForm token={token} accounts={accounts} asset={asset} onSaved={a => { setAsset(a); setEditing(false) }} onCancel={() => setEditing(false)} />
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-3">
            <Figure label={t('assets.fact.writtenOff')} value={<Money minor={asset.accumulated_minor} currency={currency} />} />
            <Figure label={t('assets.fact.bookValue')} value={<Money minor={asset.book_value_minor} currency={currency} />} strong />
            {disposed && (
              <Figure label={t('assets.disposedOn', { date: formatDate(asset.disposed_on ?? '') })}
                value={<span data-testid="asset-result">{t((asset.result_minor ?? 0) >= 0 ? 'assets.gain' : 'assets.loss')}{' '}
                  <Money minor={Math.abs(asset.result_minor ?? 0)} currency={currency} /></span>} />
            )}
          </div>
          <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1 text-xs">
            {facts.map(([k, v]) => (
              <div key={k} className="contents"><dt className="text-ink-4">{k}</dt><dd className="text-ink">{v}</dd></div>
            ))}
          </dl>
          <Schedule asset={asset} currency={currency} />
        </>
      )}
      {disposing && (
        <DisposeDialog accounts={accounts} purchaseDate={asset.purchase_date} busy={busy} onClose={() => setDisposing(false)}
          onDispose={body => act(async () => { const a = await disposeAsset(token, id, body); setDisposing(false); return a })} />
      )}
    </div>
  )
}

function Figure({ label: text, value, strong }: { label: string; value: React.ReactNode; strong?: boolean }) {
  return (
    <div className="rounded-lg border border-line px-3 py-2">
      <div className="text-2xs text-ink-4">{text}</div>
      <div className={clsx('tabular-nums', strong ? 'text-base font-semibold text-ink' : 'text-sm text-ink')}>{value}</div>
    </div>
  )
}

// Schedule: each month written off with what is written off by then;
// past months link to their journal entry once posted.
function Schedule({ asset, currency }: { asset: FixedAssetDetail; currency: string }) {
  const { t } = useTranslation('journal')
  const { formatMonthYear } = useDateFormat()
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold text-ink">{t('assets.schedule.title')}</h2>
      <table className="w-full max-w-2xl text-xs" data-testid="asset-schedule">
        <thead className="border-b border-line text-ink-4">
          <tr>
            <th className="px-3 py-1.5 text-left font-medium">{t('assets.schedule.month')}</th>
            <th className="px-3 py-1.5 text-right font-medium">{t('assets.schedule.amount')}</th>
            <th className="px-3 py-1.5 text-right font-medium">{t('assets.schedule.after')}</th>
            <th className="px-3 py-1.5 text-left font-medium">{t('assets.schedule.status')}</th>
          </tr>
        </thead>
        <tbody>
          {asset.schedule.map(m => (
            <tr key={m.month} className={clsx('border-b border-line/40', !m.written && 'text-ink-3')}>
              <td className="px-3 py-1">{formatMonthYear(m.month)}</td>
              <td className="px-3 py-1 text-right tabular-nums"><Money minor={m.amount_minor} currency={currency} /></td>
              <td className="px-3 py-1 text-right tabular-nums"><Money minor={m.accumulated_minor} currency={currency} /></td>
              <td className="px-3 py-1">
                {m.entry_id ? (
                  <EntityLink type="journal-entry" id={m.entry_id} className="text-accent hover:underline">{t('assets.schedule.posted')}</EntityLink>
                ) : m.written ? t('assets.schedule.due') : t('assets.schedule.planned')}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  )
}

function DisposeDialog({ accounts, purchaseDate, busy, onClose, onDispose }: {
  accounts: LedgerAccount[]
  purchaseDate: string
  busy: boolean
  onClose: () => void
  onDispose: (body: { disposed_on: string; proceeds_minor: number; proceeds_account_id: string | null }) => void
}) {
  const { t } = useTranslation('journal')
  const [on, setOn] = useState(today())
  const [proceeds, setProceeds] = useState('0.00')
  const [account, setAccount] = useState('')
  const [error, setError] = useState('')
  const minor = parseMinor(proceeds)

  function submit(e: FormEvent) {
    e.preventDefault()
    if (minor === null || minor < 0) {
      setError(t('assets.form.badAmount'))
      return
    }
    onDispose({ disposed_on: on, proceeds_minor: minor, proceeds_account_id: minor > 0 ? account : null })
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!busy}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`} aria-label={t('assets.disposeTitle')}>
        <h3 className="text-sm font-semibold text-ink">{t('assets.disposeTitle')}</h3>
        <p className="text-xs text-ink-3">{t('assets.disposeIntro')}</p>
        <div>
          <label htmlFor="dispose-on" className={label}>{t('assets.disposeOn')}</label>
          <input id="dispose-on" type="date" required min={purchaseDate} value={on} onChange={e => setOn(e.target.value)} className={input} />
        </div>
        <div>
          <label htmlFor="dispose-proceeds" className={label}>{t('assets.proceeds')}</label>
          <input id="dispose-proceeds" inputMode="decimal" value={proceeds} onChange={e => setProceeds(e.target.value)} className={`${input} text-right tabular-nums`} />
        </div>
        {minor !== null && minor > 0 && (
          <div>
            <span className={label}>{t('assets.proceedsAccount')}</span>
            <AccountSelect id="dispose-account" label={t('assets.proceedsAccount')} accounts={accounts} value={account} onChange={setAccount} />
            <p className="mt-0.5 text-2xs text-ink-4">{t('assets.proceedsAccountHelp')}</p>
          </div>
        )}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex gap-2">
          <button type="submit" className={primary} disabled={busy || (minor !== null && minor > 0 && !account)}>
            {busy ? t('assets.saving') : t('assets.dispose')}
          </button>
          <button type="button" className={secondary} onClick={onClose} disabled={busy}>{t('assets.cancel')}</button>
        </div>
      </form>
    </Dialog>
  )
}
