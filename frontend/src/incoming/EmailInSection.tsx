import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, MailCheck, TriangleAlert } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { MailFilters } from './MailFilters'
import { deleteMailbox, getMailbox, saveMailbox, testMailbox, type MailSecurity, type Mailbox, type MailboxInput } from './mailboxApi'

const PORTS: Record<MailSecurity, number> = { tls: 993, starttls: 143, none: 143 }

const empty: MailboxInput = { enabled: true, host: '', port: 993, security: 'tls', username: '', password: '', folder: 'INBOX', processed_folder: 'Processed' }

function formOf(m: Mailbox): MailboxInput {
  return { enabled: m.enabled, host: m.host, port: m.port, security: m.security, username: m.username, password: '', folder: m.folder, processed_folder: m.processed_folder }
}

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'

// The shop's own mailbox that suppliers' invoices and receipts are
// forwarded to: read every few minutes into draft incoming documents.
// Owners and admins set it up; the password is never shown again.
export function EmailInSection() {
  const { token } = useAuth()
  const { t } = useTranslation(['settings', 'common', 'errors'])
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [saved, setSaved] = useState<Mailbox | null>(null)
  const [form, setForm] = useState<MailboxInput>(empty)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState<'' | 'save' | 'test' | 'remove'>('')
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  useEffect(() => {
    let live = true
    getMailbox(token ?? '')
      .then(m => { if (!live) return; setSaved(m); setForm(m ? formOf(m) : empty) })
      .catch(err => { if (live) setMessage({ ok: false, text: apiErrorText(err) ?? t('emailIn.loadFailed') }) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token, t])

  const set = <K extends keyof MailboxInput>(key: K, value: MailboxInput[K]) => { setForm(f => ({ ...f, [key]: value })); setMessage(null) }

  function body(): MailboxInput {
    const { password, ...rest } = form
    return { ...rest, password: password || null }
  }

  async function run(kind: 'save' | 'test') {
    setBusy(kind)
    setMessage(null)
    try {
      if (kind === 'save') {
        const m = await saveMailbox(token ?? '', body())
        setSaved(m)
        setForm(formOf(m))
        setMessage({ ok: true, text: t('savedMessage') })
      } else {
        await testMailbox(token ?? '', body())
        setMessage({ ok: true, text: t('emailIn.testOk') })
      }
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('emailIn.saveFailed') })
    } finally {
      setBusy('')
    }
  }

  async function remove() {
    if (!(await confirm({ title: t('emailIn.removeConfirm'), confirmLabel: t('emailIn.remove'), destructive: true }))) return
    setBusy('remove')
    try {
      await deleteMailbox(token ?? '')
      setSaved(null)
      setForm(empty)
    } catch (err) {
      setMessage({ ok: false, text: apiErrorText(err) ?? t('emailIn.saveFailed') })
    } finally {
      setBusy('')
    }
  }

  if (loading) return <Loader2 size={16} className="animate-spin text-ink-4" aria-label={t('common:status.loading')} />

  const failing = saved && saved.failures > 0
  return (
    <div className="max-w-2xl space-y-4">
      {confirmDialog}
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('emailIn.title')}</h2>
        <p className="text-xs text-ink-4">{t('emailIn.intro')}</p>
      </div>

      {failing && (
        <p role="status" className="flex items-start gap-2 px-3 py-2 rounded-lg bg-warning/10 text-xs text-ink-2" data-testid="email-in-failing">
          <TriangleAlert size={14} className="text-warning shrink-0 mt-px" aria-hidden />
          {t('emailIn.failing', {
            count: saved.failures,
            reason: saved.last_error_code ? t(`errors:${saved.last_error_code}` as 'errors:EMAIL_IN_FAILED') : '',
            time: saved.next_attempt_at ? formatDateTime(saved.next_attempt_at) : '',
          })}
        </p>
      )}
      {saved && !failing && saved.last_checked_at && (
        <p className="flex items-center gap-2 text-xs text-ink-3"><MailCheck size={14} className="text-success" aria-hidden />{t('emailIn.lastChecked', { time: formatDateTime(saved.last_checked_at) })}</p>
      )}
      {!saved && <p className="text-xs text-ink-3">{t('emailIn.notSetUp')}</p>}

      <form className="bg-raised rounded-xl border border-line p-4 space-y-4" onSubmit={e => { e.preventDefault(); void run('save') }}>
        <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
          <input type="checkbox" checked={form.enabled} onChange={e => set('enabled', e.target.checked)} className="rounded accent-accent-solid w-3.5 h-3.5" />
          {t('emailIn.enabled')}
        </label>
        <div className="grid grid-cols-1 sm:grid-cols-[1fr_8rem_10rem] gap-3">
          <div>
            <label htmlFor="email-in-host" className={label}>{t('emailIn.host')}</label>
            <input id="email-in-host" className={field} value={form.host} onChange={e => set('host', e.target.value)} placeholder={t('emailIn.hostPlaceholder')} autoComplete="off" />
          </div>
          <div>
            <label htmlFor="email-in-port" className={label}>{t('emailIn.port')}</label>
            <input id="email-in-port" type="number" min={1} max={65535} className={field} value={form.port} onChange={e => set('port', parseInt(e.target.value, 10) || 0)} />
          </div>
          <div>
            <label htmlFor="email-in-security" className={label}>{t('emailIn.security')}</label>
            <select id="email-in-security" className={field} value={form.security}
              onChange={e => { const s = e.target.value as MailSecurity; setForm(f => ({ ...f, security: s, port: f.port === PORTS[f.security] ? PORTS[s] : f.port })); setMessage(null) }}>
              <option value="tls">{t('emailIn.securityTls')}</option>
              <option value="starttls">{t('emailIn.securityStarttls')}</option>
              <option value="none">{t('emailIn.securityNone')}</option>
            </select>
          </div>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label htmlFor="email-in-username" className={label}>{t('emailIn.username')}</label>
            <input id="email-in-username" className={field} value={form.username} onChange={e => set('username', e.target.value)} autoComplete="off" />
          </div>
          <div>
            <label htmlFor="email-in-password" className={label}>{t('emailIn.password')}</label>
            <input id="email-in-password" type="password" className={field} value={form.password ?? ''} onChange={e => set('password', e.target.value)}
              placeholder={saved?.has_password ? t('emailIn.passwordKept') : ''} autoComplete="new-password" />
          </div>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label htmlFor="email-in-folder" className={label}>{t('emailIn.folder')}</label>
            <input id="email-in-folder" className={field} value={form.folder} onChange={e => set('folder', e.target.value)} />
          </div>
          <div>
            <label htmlFor="email-in-processed" className={label}>{t('emailIn.processedFolder')}</label>
            <input id="email-in-processed" className={field} value={form.processed_folder} onChange={e => set('processed_folder', e.target.value)} aria-describedby="email-in-processed-help" />
            <p id="email-in-processed-help" className="text-2xs text-ink-4 mt-1">{t('emailIn.processedHelp')}</p>
          </div>
        </div>
        {message && <p role={message.ok ? 'status' : 'alert'} className={message.ok ? 'text-xs text-success' : 'text-xs text-danger'}>{message.text}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <button type="submit" disabled={busy !== ''} className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'save' ? t('common:actions.saving') : t('emailIn.save')}
          </button>
          <button type="button" onClick={() => { void run('test') }} disabled={busy !== ''} className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">
            {busy === 'test' ? t('emailIn.testing') : t('emailIn.test')}
          </button>
          {saved && (
            <button type="button" onClick={() => { void remove() }} disabled={busy !== ''} className="ml-auto px-3 py-1.5 rounded-lg text-xs text-danger hover:bg-hover disabled:opacity-50">
              {t('emailIn.remove')}
            </button>
          )}
        </div>
      </form>
      {saved && <MailFilters token={token ?? ''} />}
    </div>
  )
}
