import { useEffect, useState } from 'react'
import { AlertTriangle, Building, Globe, KeyRound, Loader2, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { checkKvkWebsiteSearch, getLookupSettings, removeKvkKey, saveLookupSettings, setKvkKey, setKvkWebsiteSearch, testKvkKey } from './api'
import { forgetLookupAvailability } from './useLookupAvailability'
import type { KvkEnvironment, LookupSettings } from './types'

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'
const primary = 'px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50'
const secondary = 'px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50'
const check = 'rounded accent-accent-solid w-3.5 h-3.5'

type Busy = '' | 'save' | 'key' | 'remove' | 'test' | 'website' | 'check'

// Settings > Lookups: an owner or admin switches on checking EU VAT
// numbers with VIES and finding businesses in the KVK register, and
// pastes the shop's KVK API key (kept sealed, never shown again). Lookups
// run only when someone clicks them, and send only the number or name.
// Without a key, KVK searches can use the experimental search of the KVK
// website instead: unofficial, off by default, switched on here.
export function LookupSettingsSection() {
  const { t } = useTranslation(['lookups', 'common'])
  const { token } = useAuth()
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [saved, setSaved] = useState<LookupSettings | null>(null)
  const [vies, setVies] = useState(false)
  const [kvk, setKvk] = useState(false)
  const [env, setEnv] = useState<KvkEnvironment>('production')
  const [key, setKey] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState<Busy>('')
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  function show(s: LookupSettings) {
    setSaved(s)
    setVies(s.vies_enabled)
    setKvk(s.kvk_enabled)
    setEnv(s.kvk_environment)
  }

  useEffect(() => {
    let live = true
    getLookupSettings(token ?? '')
      .then(s => { if (live) show(s) })
      .catch(err => { if (live) setLoadError(apiErrorText(err) ?? t('settings.loadFailed')) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token, t])

  async function run(kind: Busy, fn: () => Promise<LookupSettings | null>, ok: string) {
    setBusy(kind)
    setMessage(null)
    try {
      const s = await fn()
      if (s) show(s)
      forgetLookupAvailability()
      setMessage({ ok: true, text: ok })
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('settings.failed') })
    } finally {
      setBusy('')
    }
  }

  const save = () => run('save', () => saveLookupSettings(token ?? '', { vies_enabled: vies, kvk_enabled: kvk, kvk_environment: env }), t('settings.saved'))
  const saveKey = () => run('key', async () => {
    const s = await setKvkKey(token ?? '', key)
    setKey('')
    return s
  }, t('settings.keySaved'))
  const test = () => run('test', async () => { await testKvkKey(token ?? ''); return null }, t('settings.keyWorks'))
  const switchWebsite = (on: boolean) => run('website', () => setKvkWebsiteSearch(token ?? '', on), on ? t('settings.websiteOn') : t('settings.websiteOff'))
  const checkWebsite = () => run('check', async () => { await checkKvkWebsiteSearch(token ?? ''); return null }, t('settings.websiteWorks'))

  async function remove() {
    if (!(await confirm({ title: t('settings.removeKeyConfirm'), message: t('settings.removeKeyText'), confirmLabel: t('settings.removeKey'), destructive: true }))) return
    await run('remove', () => removeKvkKey(token ?? ''), t('settings.keyRemoved'))
  }

  if (loading) return <Loader2 size={16} className="animate-spin text-ink-4" aria-label={t('common:status.loading')} />

  const header = (
    <div>
      <h2 className="text-base font-semibold text-ink mb-1">{t('settings.title')}</h2>
      <p className="text-xs text-ink-4">{t('settings.intro')}</p>
    </div>
  )
  if (!saved) {
    return (
      <div className="max-w-2xl space-y-4">
        {header}
        <p role="alert" className="text-xs text-danger">{loadError}</p>
      </div>
    )
  }

  const dirty = vies !== saved.vies_enabled || kvk !== saved.kvk_enabled || env !== saved.kvk_environment
  const keySet = saved.kvk_key_set_at !== null
  return (
    <div className="max-w-2xl space-y-4">
      {confirmDialog}
      {header}

      <form className="bg-raised rounded-xl border border-line p-4 space-y-4" onSubmit={e => { e.preventDefault(); void save() }}>
        <section className="space-y-1" aria-labelledby="lookups-vies">
          <h3 id="lookups-vies" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><ShieldCheck size={13} aria-hidden /> {t('settings.viesTitle')}</h3>
          <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
            <input type="checkbox" checked={vies} onChange={e => { setVies(e.target.checked); setMessage(null) }} className={check}
              aria-describedby="lookups-vies-help" />
            {t('settings.viesEnabled')}
          </label>
          <p id="lookups-vies-help" className="text-2xs text-ink-4 pl-[22px]">{t('settings.viesHelp')}</p>
        </section>

        <section className="border-t border-line pt-4 space-y-3" aria-labelledby="lookups-kvk">
          <h3 id="lookups-kvk" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Building size={13} aria-hidden /> {t('settings.kvkTitle')}</h3>
          <div className="space-y-1">
            <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
              <input type="checkbox" checked={kvk} onChange={e => { setKvk(e.target.checked); setMessage(null) }} className={check}
                aria-describedby="lookups-kvk-help" />
              {t('settings.kvkEnabled')}
            </label>
            <p id="lookups-kvk-help" className="text-2xs text-ink-4 pl-[22px]">{t('settings.kvkHelp')}</p>
          </div>
          <div className="max-w-xs">
            <label htmlFor="lookups-kvk-env" className={label}>{t('settings.environment')}</label>
            <select id="lookups-kvk-env" value={env} onChange={e => { setEnv(e.target.value as KvkEnvironment); setMessage(null) }} className={field}>
              <option value="production">{t('settings.production')}</option>
              <option value="test">{t('settings.test')}</option>
            </select>
          </div>
        </section>

        <div className="flex items-center gap-2">
          <button type="submit" disabled={!dirty || busy !== ''} className={primary}>
            {busy === 'save' ? t('common:actions.saving') : t('common:actions.save')}
          </button>
        </div>
      </form>

      <section className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-labelledby="lookups-key">
        <div>
          <h3 id="lookups-key" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><KeyRound size={13} aria-hidden /> {t('settings.keyTitle')}</h3>
          <p className="text-xs text-ink-4 mt-1">{t('settings.keyIntro')}</p>
        </div>
        {keySet ? (
          <p className="text-xs text-ink-2" data-testid="kvk-key-state">
            {t('settings.keySetAt', { date: formatDateTime(saved.kvk_key_set_at ?? '') })}
            {saved.kvk_key_fingerprint && <span className="block text-2xs text-ink-4 font-mono">{t('settings.fingerprint', { fingerprint: saved.kvk_key_fingerprint })}</span>}
          </p>
        ) : (
          <p className="text-xs text-ink-3" data-testid="kvk-key-state">{t('settings.noKey')}</p>
        )}
        <form className="flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); void saveKey() }}>
          <div className="flex-1 min-w-[14rem]">
            <label htmlFor="lookups-kvk-key" className={label}>{keySet ? t('settings.replaceKey') : t('settings.apiKey')}</label>
            <input id="lookups-kvk-key" type="password" value={key} onChange={e => { setKey(e.target.value); setMessage(null) }}
              autoComplete="off" spellCheck={false} className={field} />
          </div>
          <button type="submit" disabled={key.trim() === '' || busy !== ''} className={primary}>
            {busy === 'key' ? t('common:actions.saving') : t('settings.saveKey')}
          </button>
        </form>
        {keySet && (
          <div className="flex flex-wrap gap-2">
            <button type="button" onClick={() => void test()} disabled={busy !== ''} className={secondary}>
              {busy === 'test' ? t('settings.testing') : t('settings.testKey')}
            </button>
            <button type="button" onClick={() => void remove()} disabled={busy !== ''} className={secondary}>
              {t('settings.removeKey')}
            </button>
          </div>
        )}
      </section>

      <section className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-labelledby="lookups-website">
        <div>
          <h3 id="lookups-website" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Globe size={13} aria-hidden /> {t('settings.websiteTitle')}</h3>
          <p className="text-xs text-ink-4 mt-1">{t('settings.websiteIntro')}</p>
        </div>
        <p id="lookups-website-warning" className="flex items-start gap-1.5 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-ink-2">
          <AlertTriangle size={13} className="text-warning shrink-0 mt-px" aria-hidden />
          <span>{t('settings.websiteWarning')}</span>
        </p>
        <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
          <input type="checkbox" checked={saved.kvk_website_enabled} disabled={busy !== ''} onChange={e => void switchWebsite(e.target.checked)}
            className={check} aria-describedby="lookups-website-warning" />
          {t('settings.websiteEnabled')}
        </label>
        {saved.kvk_website_enabled && saved.kvk_source === 'api' && (
          <p className="text-2xs text-ink-4" data-testid="kvk-website-state">{t('settings.websiteStandby')}</p>
        )}
        <div className="flex flex-wrap gap-2">
          <button type="button" onClick={() => void checkWebsite()} disabled={busy !== ''} className={secondary}>
            {busy === 'check' ? t('settings.checking') : t('settings.websiteCheck')}
          </button>
        </div>
      </section>

      {message && (
        <p role={message.ok ? 'status' : 'alert'} className={message.ok ? 'text-xs text-success' : 'text-xs text-danger'}>{message.text}</p>
      )}
    </div>
  )
}
