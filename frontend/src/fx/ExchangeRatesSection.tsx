import { useEffect, useState } from 'react'
import { History, Landmark, Loader2, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { deleteExchangeRate, fetchEcbRates, getExchangeRateSettings, listExchangeRateHistory, saveExchangeRateSettings, setExchangeRate } from './api'
import { useExchangeRates } from './hooks/useExchangeRates'
import { formatRate, parseRate } from './rate'
import type { ExchangeRate, ExchangeRateSettings } from './types'

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'
const primary = 'px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50'
const secondary = 'px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50'
const check = 'rounded accent-accent-solid w-3.5 h-3.5'
const card = 'bg-raised rounded-xl border border-line p-4 space-y-3'
const th = 'text-left text-2xs text-ink-4 caps-label font-normal py-1.5 pr-3'
const td = 'py-1.5 pr-3 text-xs text-ink-2'

type Message = { ok: boolean; text: string } | null

function SourceBadge({ source }: { source: ExchangeRate['source'] }) {
  const { t } = useTranslation('settings')
  return (
    <span className="inline-block px-1.5 py-0.5 rounded bg-surface border border-line text-2xs text-ink-3">
      {source === 'ecb' ? t('fx.sourceEcb') : t('fx.sourceManual')}
    </span>
  )
}

// Settings > Exchange rates: the rate per currency against the shop's own
// currency, by day. Rates are typed in by hand or, once switched on, taken
// from the ECB's reference rates every working day; on a day with both,
// the hand-typed one counts. Channels running in another currency price
// with today's rate.
export function ExchangeRatesSection() {
  const { t } = useTranslation(['settings', 'common'])
  const { token } = useAuth()
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const current = useExchangeRates(token ?? '')

  const [saved, setSaved] = useState<ExchangeRateSettings | null>(null)
  const [ecb, setEcb] = useState(false)
  const [busy, setBusy] = useState<'' | 'settings' | 'fetch' | 'rate'>('')
  const [message, setMessage] = useState<Message>(null)

  const [currency, setCurrency] = useState('')
  const [date, setDate] = useState('')
  const [rateText, setRateText] = useState('')
  const [formError, setFormError] = useState('')

  const [historyOf, setHistoryOf] = useState('')
  const [history, setHistory] = useState<ExchangeRate[]>([])

  useEffect(() => {
    let live = true
    getExchangeRateSettings(token ?? '')
      .then(s => { if (live) { setSaved(s); setEcb(s.ecb_enabled) } })
      .catch(err => { if (live) setMessage({ ok: false, text: apiErrorText(err) ?? t('fx.loadFailed') }) })
    return () => { live = false }
  }, [token, t])

  // The date starts on the shop's today, once it is known; clearing it
  // later leaves it empty.
  const [dateSet, setDateSet] = useState(false)
  useEffect(() => {
    if (current.date && !dateSet) { setDate(current.date); setDateSet(true) }
  }, [current.date, dateSet])

  async function showHistory(code: string) {
    setHistoryOf(code)
    try {
      setHistory(await listExchangeRateHistory(token ?? '', code))
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('fx.loadFailed') })
    }
  }

  async function reload() {
    await current.refresh()
    if (historyOf) await showHistory(historyOf)
  }

  async function fetchNow() {
    setBusy('fetch')
    setMessage(null)
    try {
      const res = await fetchEcbRates(token ?? '')
      setMessage({ ok: true, text: res.days > 0 ? t('fx.fetched', { count: res.days }) : t('fx.upToDate') })
      setSaved(await getExchangeRateSettings(token ?? ''))
      await reload()
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('fx.fetchFailed') })
    } finally {
      setBusy('')
    }
  }

  async function saveSettings() {
    setBusy('settings')
    setMessage(null)
    try {
      const s = await saveExchangeRateSettings(token ?? '', { ecb_enabled: ecb })
      setSaved(s)
      setMessage({ ok: true, text: t('fx.settingsSaved') })
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('fx.saveFailed') })
      setBusy('')
      return
    }
    setBusy('')
    if (ecb) await fetchNow()
  }

  async function saveRate() {
    setFormError('')
    const code = currency.trim().toUpperCase()
    if (!/^[A-Z]{3}$/.test(code)) { setFormError(t('fx.currencyInvalid')); return }
    const micros = parseRate(rateText)
    if (micros === null) { setFormError(t('fx.rateInvalid')); return }
    if (!date) { setFormError(t('fx.dateRequired')); return }
    setBusy('rate')
    try {
      await setExchangeRate(token ?? '', code, date, micros)
      setCurrency('')
      setRateText('')
      setMessage({ ok: true, text: t('fx.rateSaved', { code }) })
      await reload()
    } catch (err) {
      setFormError(apiErrorText(err) ?? t('fx.saveFailed'))
    } finally {
      setBusy('')
    }
  }

  async function remove(r: ExchangeRate) {
    const ok = await confirm({
      title: t('fx.removeTitle', { code: r.currency_code, date: formatDate(r.rate_date) }),
      message: t('fx.removeMessage'), confirmLabel: t('fx.removeConfirm'), destructive: true,
    })
    if (!ok) return
    try {
      await deleteExchangeRate(token ?? '', r.currency_code, r.rate_date)
      await reload()
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('fx.removeFailed') })
    }
  }

  const base = current.baseCurrency || saved?.base_currency || ''

  return (
    <div className="max-w-2xl space-y-4">
      {confirmDialog}
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('fx.title')}</h2>
        <p className="text-xs text-ink-4">{t('fx.intro')}</p>
      </div>

      {message && (
        <p role={message.ok ? 'status' : 'alert'} className={message.ok ? 'text-xs text-success' : 'text-xs text-danger'}>{message.text}</p>
      )}

      <form className={card} aria-labelledby="fx-ecb" onSubmit={e => { e.preventDefault(); void saveSettings() }}>
        <h3 id="fx-ecb" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Landmark size={13} aria-hidden /> {t('fx.ecbTitle')}</h3>
        <div className="space-y-1">
          <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
            <input type="checkbox" checked={ecb} disabled={!saved} onChange={e => { setEcb(e.target.checked); setMessage(null) }} className={check}
              aria-describedby="fx-ecb-help" />
            {t('fx.ecbEnabled')}
          </label>
          <p id="fx-ecb-help" className="text-2xs text-ink-4 pl-[22px]">{t('fx.ecbHelp')}</p>
        </div>
        {saved?.ecb_enabled && (
          <p className="text-2xs text-ink-4" data-testid="fx-ecb-last">
            {saved.last_ecb_date ? t('fx.ecbLast', { date: formatDate(saved.last_ecb_date) }) : t('fx.ecbNone')}
          </p>
        )}
        <div className="flex items-center gap-2">
          <button type="submit" disabled={!saved || ecb === saved.ecb_enabled || busy !== ''} className={primary}>
            {busy === 'settings' ? t('common:actions.saving') : t('common:actions.save')}
          </button>
          {saved?.ecb_enabled && (
            <button type="button" onClick={() => void fetchNow()} disabled={busy !== ''} className={secondary}>
              {busy === 'fetch' ? t('fx.fetching') : t('fx.fetchNow')}
            </button>
          )}
        </div>
      </form>

      <section className={card} aria-labelledby="fx-today">
        <div>
          <h3 id="fx-today" className="text-xs font-semibold text-ink">{t('fx.todayTitle')}</h3>
          {base && <p className="text-2xs text-ink-4 mt-1">{t('fx.todayHelp', { base })}</p>}
        </div>
        {current.loading && <Loader2 size={14} className="animate-spin text-ink-4" aria-label={t('common:status.loading')} />}
        {current.error && <p role="alert" className="text-xs text-danger">{current.error}</p>}
        {!current.loading && current.rates.length === 0 && <p className="text-xs text-ink-4">{t('fx.none')}</p>}
        {current.rates.length > 0 && (
          <table className="w-full" aria-labelledby="fx-today">
            <thead>
              <tr><th className={th}>{t('fx.currency')}</th><th className={th}>{t('fx.rate')}</th><th className={th}>{t('fx.date')}</th><th className={th}>{t('fx.source')}</th><th className={th}><span className="sr-only">{t('fx.history')}</span></th></tr>
            </thead>
            <tbody>
              {current.rates.map(r => (
                <tr key={r.currency_code} className="border-t border-line">
                  <td className={`${td} font-medium`}>{r.currency_code}</td>
                  <td className={`${td} tabular-nums`}>{formatRate(r.rate_micros)}</td>
                  <td className={td}>{formatDate(r.rate_date)}</td>
                  <td className={td}><SourceBadge source={r.source} /></td>
                  <td className={`${td} text-right`}>
                    <button type="button" onClick={() => void showHistory(r.currency_code)} className="inline-flex items-center gap-1 text-2xs text-ink-3 hover:text-ink"
                      aria-label={t('fx.historyOf', { code: r.currency_code })}>
                      <History size={12} aria-hidden /> {t('fx.history')}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {historyOf && (
        <section className={card} aria-labelledby="fx-history">
          <h3 id="fx-history" className="text-xs font-semibold text-ink">{t('fx.historyOf', { code: historyOf })}</h3>
          {history.length === 0 ? <p className="text-xs text-ink-4">{t('fx.none')}</p> : (
            <div className="max-h-80 overflow-y-auto">
              <table className="w-full" aria-labelledby="fx-history">
                <thead>
                  <tr><th className={th}>{t('fx.date')}</th><th className={th}>{t('fx.rate')}</th><th className={th}>{t('fx.source')}</th><th className={th}><span className="sr-only">{t('fx.removeConfirm')}</span></th></tr>
                </thead>
                <tbody>
                  {history.map(r => (
                    <tr key={`${r.rate_date}-${r.source}`} className="border-t border-line">
                      <td className={td}>{formatDate(r.rate_date)}</td>
                      <td className={`${td} tabular-nums`}>{formatRate(r.rate_micros)}</td>
                      <td className={td}><SourceBadge source={r.source} /></td>
                      <td className={`${td} text-right`}>
                        {r.source === 'manual' && (
                          <button type="button" onClick={() => void remove(r)} className="text-ink-4 hover:text-danger"
                            aria-label={t('fx.removeLabel', { code: r.currency_code, date: formatDate(r.rate_date) })}>
                            <Trash2 size={12} aria-hidden />
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      <form className={card} aria-labelledby="fx-add" onSubmit={e => { e.preventDefault(); void saveRate() }}>
        <div>
          <h3 id="fx-add" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Plus size={13} aria-hidden /> {t('fx.addTitle')}</h3>
          <p className="text-2xs text-ink-4 mt-1">{t('fx.addHelp', { base: base || t('fx.yourCurrency') })}</p>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div>
            <label htmlFor="fx-currency" className={label}>{t('fx.currency')}</label>
            <input id="fx-currency" value={currency} maxLength={3} autoComplete="off"
              onChange={e => { setCurrency(e.target.value.toUpperCase()); setFormError('') }} className={`${field} uppercase`} />
          </div>
          <div>
            <label htmlFor="fx-date" className={label}>{t('fx.date')}</label>
            <input id="fx-date" type="date" value={date} onChange={e => { setDate(e.target.value); setFormError('') }} className={field} />
          </div>
          <div>
            <label htmlFor="fx-rate" className={label}>{t('fx.rate')}</label>
            <input id="fx-rate" value={rateText} inputMode="decimal" autoComplete="off" placeholder="1.0876"
              onChange={e => { setRateText(e.target.value); setFormError('') }} className={`${field} tabular-nums`} />
          </div>
        </div>
        {formError && <p role="alert" className="text-xs text-danger">{formError}</p>}
        <button type="submit" disabled={busy !== ''} className={primary}>
          {busy === 'rate' ? t('common:actions.saving') : t('fx.saveRate')}
        </button>
      </form>
    </div>
  )
}
