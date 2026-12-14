import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { Link } from 'react-router-dom'
import { Check, Copy, KeyRound, Landmark, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { checkEnableBanking, getConnectionSettings, removeEnableBankingKey, saveConnectionSettings, setEnableBankingKey } from './api'
import { RevolutDraftsSettings } from './RevolutDraftsSettings'
import type { BankConnectionSettings } from './types'

// The biggest key file read; an RSA key of 4096 bits is about 3.3 KB.
const MAX_KEY_BYTES = 16 * 1024

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'
const secondary = 'px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50'

// readText reads a small text file.
function readText(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result ?? ''))
    reader.onerror = () => reject(reader.error ?? new Error('read failed'))
    reader.readAsText(file)
  })
}

type Busy = '' | 'save' | 'key' | 'check' | 'remove'

// Settings > Bank connections: an owner or admin switches live bank
// connections on for the shop and sets up its own Enable Banking
// application (id and private key). The key is uploaded once and never
// shown again; only its fingerprint is. Revolut Business keys are pasted
// on the Bank connections page itself.
export function BankConnectionSettingsSection() {
  const { token } = useAuth()
  const { t } = useTranslation(['bank', 'common', 'errors'])
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [saved, setSaved] = useState<BankConnectionSettings | null>(null)
  const [enabled, setEnabled] = useState(false)
  const [appId, setAppId] = useState('')
  const [cleanupDays, setCleanupDays] = useState('30')
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState<Busy>('')
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)
  const [copied, setCopied] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  function show(s: BankConnectionSettings) {
    setSaved(s)
    setEnabled(s.enabled)
    setAppId(s.enable_banking_app_id)
    setCleanupDays(String(s.cleanup_after_days))
  }

  useEffect(() => {
    let live = true
    getConnectionSettings(token ?? '')
      .then(s => { if (live) show(s) })
      .catch(err => { if (live) setLoadError(apiErrorText(err) ?? t('settings.loadFailed')) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token, t])

  async function run(kind: Busy, fn: () => Promise<BankConnectionSettings | void>, ok: string) {
    setBusy(kind)
    setMessage(null)
    try {
      const s = await fn()
      if (s) show(s)
      setMessage({ ok: true, text: ok })
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('settings.failed') })
    } finally {
      setBusy('')
    }
  }

  const days = Number(cleanupDays)
  const daysValid = Number.isInteger(days) && days >= 1 && days <= 365
  const save = () => run('save', () => saveConnectionSettings(token ?? '', { enabled, enable_banking_app_id: appId.trim(), cleanup_after_days: days }), t('settings.saved'))

  async function upload(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (file.size > MAX_KEY_BYTES) {
      setMessage({ ok: false, text: t('errors:BANK_CONNECTION_INVALID_KEY') })
      return
    }
    const pem = await readText(file)
    await run('key', () => setEnableBankingKey(token ?? '', pem), t('settings.keySaved'))
  }

  async function removeKey() {
    if (!(await confirm({ title: t('settings.removeKeyConfirm'), message: t('settings.removeKeyText'), confirmLabel: t('settings.removeKey'), destructive: true }))) return
    await run('remove', () => removeEnableBankingKey(token ?? ''), t('settings.keyRemoved'))
  }

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      setCopied(false)
    }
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

  const dirty = enabled !== saved.enabled || appId.trim() !== saved.enable_banking_app_id || days !== saved.cleanup_after_days
  const keySet = saved.key_set_at !== null
  return (
    <div className="max-w-2xl space-y-4">
      {confirmDialog}
      {header}

      <form className="bg-raised rounded-xl border border-line p-4 space-y-4" onSubmit={e => { e.preventDefault(); void save() }}>
        <div>
          <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
            <input type="checkbox" checked={enabled} onChange={e => { setEnabled(e.target.checked); setMessage(null) }}
              className="rounded accent-accent-solid w-3.5 h-3.5" aria-describedby="bank-settings-enabled-help" />
            {t('settings.enabled')}
          </label>
          <p id="bank-settings-enabled-help" className="text-2xs text-ink-4 mt-1 pl-[22px]">{t('settings.enabledHelp')}</p>
        </div>

        <div>
          <label htmlFor="bank-settings-cleanup" className={label}>{t('settings.cleanupDays')}</label>
          <input id="bank-settings-cleanup" type="number" min={1} max={365} inputMode="numeric" value={cleanupDays}
            onChange={e => { setCleanupDays(e.target.value); setMessage(null) }} aria-invalid={!daysValid || undefined}
            aria-describedby="bank-settings-cleanup-help" className={`${field} w-24`} />
          <p id="bank-settings-cleanup-help" className="text-2xs text-ink-4 mt-1">{t('settings.cleanupHelp')}</p>
        </div>

        {saved.enable_banking_offered && (
          <section className="border-t border-line pt-4 space-y-3" aria-labelledby="bank-settings-eb">
            <div>
              <h3 id="bank-settings-eb" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Landmark size={13} aria-hidden /> {t('settings.ebTitle')}</h3>
              <p className="text-xs text-ink-4 mt-1">{t('settings.ebIntro')}</p>
            </div>
            <ol className="list-decimal ml-4 space-y-1 text-xs text-ink-3">
              <li>{t('settings.ebStep1')}</li>
              <li>{t('settings.ebStep2')}</li>
              <li>{t('settings.ebStep3')}</li>
            </ol>
            <div>
              <label htmlFor="bank-settings-redirect" className={label}>{t('settings.redirect')}</label>
              <div className="flex gap-2">
                <input id="bank-settings-redirect" readOnly value={saved.redirect_url} className={`${field} font-mono`} onFocus={e => e.target.select()} />
                <button type="button" onClick={() => { void copy(saved.redirect_url) }} className={`${secondary} flex items-center gap-1.5 shrink-0`}>
                  {copied ? <Check size={13} aria-hidden /> : <Copy size={13} aria-hidden />}
                  {copied ? t('settings.copied') : t('settings.copy')}
                </button>
              </div>
            </div>
            <div>
              <label htmlFor="bank-settings-app" className={label}>{t('settings.appId')}</label>
              <input id="bank-settings-app" className={`${field} font-mono`} value={appId} autoComplete="off" spellCheck={false}
                placeholder="00000000-0000-0000-0000-000000000000" onChange={e => { setAppId(e.target.value); setMessage(null) }} />
            </div>
            <div className="space-y-2">
              <p className={label}>{t('settings.key')}</p>
              {keySet ? (
                <p className="flex items-start gap-2 text-xs text-ink-2">
                  <KeyRound size={13} className="text-success shrink-0 mt-px" aria-hidden />
                  <span>
                    {t('settings.keySet', { time: formatDateTime(saved.key_set_at!) })}
                    {saved.key_fingerprint && <><br /><span className="text-ink-4">{t('settings.fingerprint')} </span><span className="font-mono">{saved.key_fingerprint}</span></>}
                  </span>
                </p>
              ) : (
                <p className="text-xs text-ink-3">{t('settings.noKey')}</p>
              )}
              <div className="flex flex-wrap items-center gap-2">
                <input ref={fileInput} id="bank-settings-key" type="file" accept=".pem,.key,application/x-pem-file,text/plain" className="sr-only"
                  onChange={e => { void upload(e) }} aria-label={t('settings.upload')} />
                <button type="button" onClick={() => fileInput.current?.click()} disabled={busy !== ''} className={secondary}>
                  {busy === 'key' ? t('settings.uploading') : keySet ? t('settings.replaceKey') : t('settings.upload')}
                </button>
                <button type="button" onClick={() => { void run('check', () => checkEnableBanking(token ?? ''), t('settings.checkOk')) }}
                  disabled={busy !== '' || !keySet || !saved.enable_banking_app_id || dirty} className={secondary}>
                  {busy === 'check' ? t('settings.checking') : t('settings.check')}
                </button>
                {keySet && (
                  <button type="button" onClick={() => { void removeKey() }} disabled={busy !== ''} className="ml-auto px-3 py-1.5 rounded-lg text-xs text-danger hover:bg-hover disabled:opacity-50">
                    {t('settings.removeKey')}
                  </button>
                )}
              </div>
              <p className="text-2xs text-ink-4">{t('settings.keyHelp')}</p>
            </div>
          </section>
        )}

        {saved.revolut_offered && (
          <section className="border-t border-line pt-4" aria-labelledby="bank-settings-revolut">
            <h3 id="bank-settings-revolut" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><KeyRound size={13} aria-hidden /> {t('connections.revolutTitle')}</h3>
            <p className="text-xs text-ink-4 mt-1">
              {t('settings.revolutText')} <Link to="/bank/connections" className="text-accent hover:underline">{t('settings.openConnections')}</Link>
            </p>
          </section>
        )}

        {saved.revolut_drafts_offered && <RevolutDraftsSettings token={token ?? ''} saved={saved} busy={busy !== ''} onSaved={s => { show(s); setMessage({ ok: true, text: t('settings.saved') }) }} />}

        {message && <p role={message.ok ? 'status' : 'alert'} className={message.ok ? 'text-xs text-success' : 'text-xs text-danger'}>{message.text}</p>}
        <div className="flex items-center gap-2">
          <button type="submit" disabled={busy !== '' || !dirty || !daysValid} className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'save' ? t('common:actions.saving') : t('settings.save')}
          </button>
        </div>
      </form>
    </div>
  )
}
