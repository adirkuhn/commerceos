import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { AlertTriangle, RotateCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { secondary } from '../bank/ui'
import { getPostingStatus, listPostingProblems, retryPostingProblem, sourcePath } from './posting'
import type { PostingProblem, PostingStatus } from './types'

const KNOWN_CODES = ['POSTING_FOREIGN_CURRENCY', 'POSTING_ACCOUNT_WITHOUT_LEDGER', 'POSTING_ROLE_ACCOUNT_MISSING', 'JOURNAL_LINE_UNKNOWN_ACCOUNT']

// What the journal page says about documents posting by themselves: a
// warning when Moneybird books them too, and the documents that could not
// be posted, each to open and fix, then try again.
export function PostingPanel({ token, canPost, version }: { token: string; canPost: boolean; version?: number }) {
  const { t } = useTranslation('journal')
  const { formatDateTime } = useDateFormat()
  const [status, setStatus] = useState<PostingStatus | null>(null)
  const [problems, setProblems] = useState<PostingProblem[]>([])
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    const [st, list] = await Promise.all([getPostingStatus(token), listPostingProblems(token)])
    setStatus(st)
    setProblems(list)
  }, [token])

  useEffect(() => {
    let live = true
    Promise.all([getPostingStatus(token), listPostingProblems(token)])
      .then(([st, list]) => { if (live) { setStatus(st); setProblems(list) } })
      .catch(() => { /* the journal still shows; this panel stays empty */ })
    return () => { live = false }
  }, [token, version])

  async function retry(p: PostingProblem) {
    setBusy(p.id)
    setError('')
    try {
      const after = await retryPostingProblem(token, p.id)
      if (after) setError(t('posting.stillFailing', { label: p.label || t(`posting.source.${p.source_type}`) }))
      await load()
    } catch (e) {
      setError(apiErrorText(e) ?? t('posting.retryFailed'))
    } finally {
      setBusy('')
    }
  }

  if (!status || (!status.moneybird_auto_sync && problems.length === 0)) return null
  return (
    <div className="px-5 py-3 border-b border-line space-y-3">
      {status.moneybird_auto_sync && (
        <p role="note" className="flex items-start gap-2 rounded-lg bg-warning/10 px-3 py-2 text-xs text-warning">
          <AlertTriangle size={14} className="shrink-0 mt-0.5" />
          <span>{t('posting.moneybird')}{' '}<Link to="/integrations" className="underline">{t('posting.moneybirdLink')}</Link></span>
        </p>
      )}
      {problems.length > 0 && (
        <section aria-label={t('posting.attention')} className="rounded-lg border border-warning/40">
          <div className="px-3 py-2 border-b border-line/60">
            <h2 className="text-xs font-semibold text-ink">{t('posting.attentionCount', { count: problems.length })}</h2>
            <p className="text-2xs text-ink-3">{t('posting.attentionIntro')}</p>
          </div>
          {error && <p role="alert" className="px-3 py-2 text-xs text-danger">{error}</p>}
          <ul>
            {problems.map(p => {
              const path = sourcePath(p.source_type, p.source_id, p.parent_id)
              const name = p.label || t(`posting.source.${p.source_type}`)
              return (
                <li key={p.id} className="flex flex-wrap items-center gap-3 px-3 py-2 border-b border-line/60 last:border-b-0 text-xs">
                  <div className="min-w-0 flex-1">
                    <p className="text-ink">
                      <span className="text-ink-4">{t(`posting.source.${p.source_type}`)}</span>{' '}
                      {path ? <Link to={path} className="text-accent hover:underline">{name}</Link> : name}
                    </p>
                    <p className="text-ink-3">{KNOWN_CODES.includes(p.code) ? t(`posting.code.${p.code}` as 'posting.code.POSTING_FOREIGN_CURRENCY') : p.code}</p>
                  </div>
                  <span className="text-2xs text-ink-4">{t('posting.tried', { count: p.attempts, when: formatDateTime(p.last_seen_at) })}</span>
                  {canPost && (
                    <button type="button" disabled={busy === p.id} onClick={() => void retry(p)} className={secondary}
                      aria-label={t('posting.retryOf', { name })}>
                      <RotateCw size={13} /> {t('posting.retry')}
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
      )}
    </div>
  )
}
