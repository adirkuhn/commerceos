import { useCallback, useEffect, useState } from 'react'
import { AlertTriangle, CheckCircle2, CircleDashed, Download, KeyRound, Loader2, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { cancelImport, decideContact, getImport, getSetup, listAdministrations, removeToken, resumeImport, startImport } from './api'
import {
  isActive, notStarted, type Administration, type ContactParty, type ContactReview, type Decision, type ImportSetup, type ImportStep,
  type MoneybirdImport,
} from './types'

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'
const primary = 'px-3 py-1.5 rounded-lg bg-accent-solid text-on-accent text-xs font-medium hover:opacity-90 disabled:opacity-50'
const secondary = 'px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50'

// How often the page checks on an import under way.
const POLL_MS = 5000

const OWNER_ROLES = ['customer_owner', 'super_admin']

/** Share of the records found so far that came in or were refused. */
function percent(steps: ImportStep[], current: number, done: boolean): number {
  if (done) return 100
  // Each step counts equally: totals are only known once a step starts.
  const parts = steps.map((s, i) => (i < current ? 1 : i > current || s.total === 0 ? 0 : (s.done + s.failed) / s.total))
  return Math.min(99, Math.round((parts.reduce((a, b) => a + b, 0) / Math.max(steps.length, 1)) * 100))
}

type Busy = '' | 'find' | 'start' | 'cancel' | 'resume' | 'decide' | 'forget'

// Settings > Import from Moneybird: the owner pastes a Moneybird API token
// (kept encrypted once Moneybird accepts it, until removed), picks the
// administration and starts a one-off import. It runs in the background;
// this page shows each step's counts, what could not come in, and lets the
// owner stop it or go on after it stopped.
export function MoneybirdImportSection() {
  const { token, user } = useAuth()
  const { t } = useTranslation(['mbimport', 'common', 'errors'])
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [current, setCurrent] = useState<MoneybirdImport | null>(null)
  const [setup, setSetup] = useState<ImportSetup | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<Busy>('')
  const [apiToken, setApiToken] = useState('')
  const [admins, setAdmins] = useState<Administration[] | null>(null)
  const [adminId, setAdminId] = useState('')
  const owner = OWNER_ROLES.includes(user?.role ?? '')

  const load = useCallback(async () => {
    try {
      const [job, s] = await Promise.all([getImport(token ?? ''), getSetup(token ?? '')])
      setCurrent(job)
      setSetup(s)
    } catch (err) {
      setError(apiErrorText(err) ?? t('loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, t])

  useEffect(() => { void load() }, [load])

  const active = current !== null && isActive(current.state)
  useEffect(() => {
    if (!active) return
    const id = window.setInterval(() => { void load() }, POLL_MS)
    return () => window.clearInterval(id)
  }, [active, load])

  async function run(kind: Busy, fn: () => Promise<void>) {
    setBusy(kind)
    setError('')
    try {
      await fn()
    } catch (err) {
      setError(apiErrorText(err) ?? t('failed'))
    } finally {
      setBusy('')
    }
  }

  const find = () => run('find', async () => {
    const list = await listAdministrations(token ?? '', apiToken.trim())
    setAdmins(list)
    setAdminId(list.length === 1 ? list[0].id : '')
    if (apiToken.trim()) {
      setSetup(await getSetup(token ?? ''))
      setApiToken('')
    }
  })

  const start = () => run('start', async () => {
    setCurrent(await startImport(token ?? '', apiToken.trim(), adminId))
    setApiToken('')
    setAdmins(null)
    await load()
  })

  const resume = () => run('resume', async () => {
    setCurrent(await resumeImport(token ?? '', apiToken.trim()))
    setApiToken('')
    await load()
  })

  const forget = () => run('forget', async () => {
    setSetup(await removeToken(token ?? ''))
    setAdmins(null)
  })

  const decide = (r: ContactReview, decision: Decision) => run('decide', async () => {
    await decideContact(token ?? '', r.kind, r.source_id, decision)
    await load()
  })

  async function cancel() {
    if (!(await confirm({ title: t('cancelTitle'), message: t('cancelText'), confirmLabel: t('cancel'), destructive: true }))) return
    await run('cancel', async () => {
      setCurrent(await cancelImport(token ?? ''))
      await load()
    })
  }

  if (loading) return <Loader2 size={16} className="animate-spin text-ink-4" aria-label={t('common:status.loading')} />

  const stopped = current !== null && (current.state === 'failed' || current.state === 'cancelled')
  const saved = setup?.token_saved ?? false
  // A token typed, or the saved one.
  const haveToken = saved || apiToken.trim() !== ''
  const tokenField = (
    <div>
      {saved && (
        <div className="flex flex-wrap items-center gap-2 mb-2" data-testid="mb-token-saved">
          <KeyRound size={13} className="text-success shrink-0" aria-hidden />
          <span className="text-xs text-ink-2">{t('tokenSaved')}</span>
          <span className="font-mono text-xs text-ink-4" aria-hidden>••••••••</span>
          <button type="button" className={secondary} disabled={busy !== '' || active} onClick={() => { void forget() }}>
            {busy === 'forget' ? t('removingToken') : t('removeToken')}
          </button>
        </div>
      )}
      <label htmlFor="mb-token" className={label}>{saved ? t('tokenReplace') : t('token')}</label>
      <input id="mb-token" type="password" className={`${field} font-mono`} value={apiToken} autoComplete="off" spellCheck={false}
        onChange={e => { setApiToken(e.target.value); setAdmins(null); setError('') }} aria-describedby="mb-token-help" />
      <p id="mb-token-help" className="text-2xs text-ink-4 mt-1">{t('tokenHelp')}</p>
    </div>
  )

  return (
    <div className="max-w-2xl space-y-4">
      {confirmDialog}
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('title')}</h2>
        <p className="text-xs text-ink-4">{t('intro')}</p>
      </div>

      {error && <p role="alert" className="text-xs text-danger">{error}</p>}

      {current && <Progress job={current} formatDateTime={formatDateTime} />}

      {current && current.review_count > 0 && (
        <Reviews job={current} owner={owner} busy={busy !== ''} onDecide={(r, d) => { void decide(r, d) }} />
      )}

      {active && owner && (
        <button type="button" onClick={() => { void cancel() }} disabled={busy !== ''} className={secondary}>
          {busy === 'cancel' ? t('cancelling') : t('cancel')}
        </button>
      )}

      {!owner && !active && <p className="text-xs text-ink-3">{t('ownerOnly')}</p>}

      {owner && stopped && (
        <form className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-label={t('resumeTitle')}
          onSubmit={e => { e.preventDefault(); void resume() }}>
          <h3 className="text-xs font-semibold text-ink">{t('resumeTitle')}</h3>
          <p className="text-xs text-ink-4">{t(saved ? 'resumeTextSaved' : 'resumeText')}</p>
          {tokenField}
          <button type="submit" disabled={busy !== '' || !haveToken} className={primary}>
            {busy === 'resume' ? t('resuming') : t('resume')}
          </button>
        </form>
      )}

      {owner && !active && (
        <form className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-label={t('startTitle')}
          onSubmit={e => { e.preventDefault(); void (admins ? start() : find()) }}>
          <h3 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Download size={13} aria-hidden /> {t(current ? 'startAgainTitle' : 'startTitle')}</h3>
          <ol className="list-decimal ml-4 space-y-1 text-xs text-ink-3">
            <li>{t(saved ? 'step1Saved' : 'step1')}</li>
            <li>{t('step2')}</li>
          </ol>
          {setup && (
            <p className="text-xs text-ink-2 rounded-lg border border-line bg-surface px-3 py-2" data-testid="mb-chart">
              {t(setup.chart_from_moneybird ? 'chartFromMoneybird' : 'chartLinked')}
            </p>
          )}
          {tokenField}
          {admins && (
            admins.length === 0 ? <p className="text-xs text-ink-3">{t('noAdministrations')}</p> : (
              <div>
                <label htmlFor="mb-admin" className={label}>{t('administration')}</label>
                <select id="mb-admin" className={field} value={adminId} onChange={e => setAdminId(e.target.value)}>
                  <option value="">{t('pick')}</option>
                  {admins.map(a => <option key={a.id} value={a.id}>{a.name} ({a.currency})</option>)}
                </select>
              </div>
            )
          )}
          <div className="flex flex-wrap gap-2">
            {!admins ? (
              <button type="submit" disabled={busy !== '' || !haveToken} className={secondary}>
                {busy === 'find' ? t('finding') : t('find')}
              </button>
            ) : (
              <button type="submit" disabled={busy !== '' || !adminId} className={primary}>
                {busy === 'start' ? t('starting') : t('start')}
              </button>
            )}
          </div>
          <p className="text-2xs text-ink-4">{t('whatComesIn')}</p>
        </form>
      )}

      <p className="text-2xs text-ink-4">{t('notAffiliated')}</p>
    </div>
  )
}

function Progress({ job, formatDateTime }: { job: MoneybirdImport; formatDateTime: (iso: string) => string }) {
  const { t } = useTranslation('mbimport')
  const done = job.state === 'done'
  const pct = percent(job.steps, job.step, done)
  const notes = job.problems.filter(p => p.note)
  const problems = job.problems.filter(p => !p.note)
  return (
    <section className="bg-raised rounded-xl border border-line p-4 space-y-3" aria-labelledby="mb-progress">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h3 id="mb-progress" className="text-xs font-semibold text-ink">{job.administration_name || job.administration_id}</h3>
          <p className="text-2xs text-ink-4">{t('startedAt', { time: formatDateTime(job.created_at) })}</p>
        </div>
        <span className="text-2xs px-2 py-0.5 rounded-full border border-line text-ink-2">{t(`state.${job.state}`)}</span>
      </div>
      <div>
        <div className="h-2 rounded-full bg-surface overflow-hidden" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}
          aria-label={t('progress')}>
          <div className={`h-full ${job.state === 'failed' ? 'bg-danger' : 'bg-accent-solid'} transition-all`} style={{ width: `${pct}%` }} />
        </div>
        <p className="text-2xs text-ink-4 mt-1">{t('percent', { pct })}</p>
      </div>
      {notStarted(job) && <p className="text-xs text-ink-3" data-testid="mb-starting">{t('startingSoon')}</p>}
      {job.last_error && (
        <p className="flex items-start gap-1.5 text-xs text-warning">
          <AlertTriangle size={13} className="shrink-0 mt-px" aria-hidden />
          <span>
            {job.last_error}
            {isActive(job.state) && job.failures > 0 && <> {t('retryAt', { time: formatDateTime(job.next_run_at) })}</>}
          </span>
        </p>
      )}
      {(job.summary.merged > 0 || job.summary.created > 0 || job.summary.to_review > 0) && (
        <p className="flex items-center gap-1.5 text-xs text-ink-2" data-testid="mb-summary">
          <Users size={13} className="text-ink-4 shrink-0" aria-hidden />
          {t('summary', { merged: job.summary.merged, created: job.summary.created, review: job.summary.to_review })}
        </p>
      )}
      <ul className="divide-y divide-line/60" aria-label={t('steps')}>
        {job.steps.map((s, i) => {
          const finished = done || i < job.step
          const now = !done && i === job.step && isActive(job.state) && !notStarted(job)
          return (
            <li key={s.kind} className="flex items-center gap-2 py-1.5 text-xs">
              {finished ? <CheckCircle2 size={13} className="text-success shrink-0" aria-hidden />
                : now ? <Loader2 size={13} className="animate-spin text-accent shrink-0" aria-hidden />
                  : <CircleDashed size={13} className="text-ink-4 shrink-0" aria-hidden />}
              <span className="flex-1 text-ink-2">{t(`kinds.${s.kind}`)}</span>
              <span className="text-ink-3 tabular-nums">
                {finished || now ? t('counts', { done: s.done, total: s.total }) : t('waiting')}
              </span>
              {s.failed > 0 && <span className="text-danger tabular-nums">{t('failedCount', { count: s.failed })}</span>}
            </li>
          )
        })}
      </ul>
      {notes.length > 0 && (
        <details className="text-xs">
          <summary className="cursor-pointer text-ink-2">{t('notes', { count: notes.length })}</summary>
          <ul className="mt-2 space-y-1">
            {notes.map(p => (
              <li key={`${p.step}-${p.source_id}`} className="text-ink-3">
                <span className="text-ink-2">{t(`kinds.${p.step}`, { defaultValue: p.step })}</span>
                {p.source_id && <span className="font-mono text-ink-4"> #{p.source_id}</span>}: {p.message}
              </li>
            ))}
          </ul>
        </details>
      )}
      {job.problem_count > 0 && (
        <details className="text-xs">
          <summary className="cursor-pointer text-ink-2">{t('problems', { count: job.problem_count })}</summary>
          <ul className="mt-2 space-y-1">
            {problems.map(p => (
              <li key={`${p.step}-${p.source_id}`} className="text-ink-3">
                <span className="text-ink-2">{t(`kinds.${p.step}`, { defaultValue: p.step })}</span>
                {p.source_id && <span className="font-mono text-ink-4"> #{p.source_id}</span>}: {p.message}
              </li>
            ))}
          </ul>
          {job.problem_count > problems.length && <p className="text-2xs text-ink-4 mt-1">{t('moreProblems', { count: job.problem_count - problems.length })}</p>}
        </details>
      )}
    </section>
  )
}

const PARTY_FIELDS = ['email', 'phone', 'vat_number', 'kvk_number', 'street', 'postal_code', 'city', 'country'] as const

function PartyCard({ title, party }: { title: string; party: ContactParty | null }) {
  const { t } = useTranslation('mbimport')
  return (
    <div className="flex-1 min-w-0 rounded-lg border border-line bg-surface p-2.5">
      <p className="text-2xs text-ink-4 caps-label mb-1">{title}</p>
      {party ? (
        <>
          <p className="text-xs font-medium text-ink break-words">{party.name}</p>
          <dl className="mt-1 space-y-0.5">
            {PARTY_FIELDS.filter(f => party[f]).map(f => (
              <div key={f} className="flex gap-1.5 text-2xs">
                <dt className="text-ink-4 shrink-0">{t(`party.${f}`)}</dt>
                <dd className="text-ink-2 break-all">{party[f]}</dd>
              </div>
            ))}
          </dl>
        </>
      ) : <p className="text-2xs text-ink-4">{t('review.gone')}</p>}
    </div>
  )
}

// Contacts whose company name alone matched a customer or supplier here:
// shown side by side, the owner merges or adds each. Documents naming
// them come in when the import runs again.
function Reviews({ job, owner, busy, onDecide }: {
  job: MoneybirdImport; owner: boolean; busy: boolean; onDecide: (r: ContactReview, d: Decision) => void
}) {
  const { t } = useTranslation('mbimport')
  return (
    <section className="bg-raised rounded-xl border border-warning/40 p-4 space-y-3" aria-labelledby="mb-reviews">
      <div>
        <h3 id="mb-reviews" className="text-xs font-semibold text-ink">{t('review.title', { count: job.review_count })}</h3>
        <p className="text-xs text-ink-4 mt-0.5">{t('review.intro')}</p>
      </div>
      <ul className="space-y-3">
        {job.reviews.map(r => (
          <li key={`${r.kind}-${r.source_id}`} className="space-y-2" aria-label={r.contact.name}>
            <div className="flex flex-col sm:flex-row gap-2">
              <PartyCard title={t(`review.fromMoneybird.${r.kind}`)} party={r.contact} />
              <PartyCard title={t(`review.here.${r.kind}`)} party={r.candidate} />
            </div>
            {owner && (
              <div className="flex flex-wrap gap-2">
                <button type="button" className={primary} disabled={busy || r.candidate === null} onClick={() => onDecide(r, 'merge')}>
                  {t('review.merge', { name: r.candidate?.name ?? '' })}
                </button>
                <button type="button" className={secondary} disabled={busy} onClick={() => onDecide(r, 'create')}>
                  {t(`review.create.${r.kind}`)}
                </button>
              </div>
            )}
          </li>
        ))}
      </ul>
      {job.review_count > job.reviews.length && <p className="text-2xs text-ink-4">{t('moreProblems', { count: job.review_count - job.reviews.length })}</p>}
      <p className="text-2xs text-ink-4">{t('review.runAgain')}</p>
    </section>
  )
}
