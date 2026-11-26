import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { setUpChart } from './api'
import type { ChartScheme, LedgerAccount } from './types'

const EMPTY = ''

function suggestedOf(scheme: ChartScheme | undefined): Set<string> {
  const out = new Set<string>()
  scheme?.headings.forEach(h => h.sections.forEach(s => { if (s.suggested) out.add(s.code) }))
  return out
}

// Pick a standard chart (common sections ticked) or start empty, then
// create the accounts. Happens once.
export function SetUpChartForm({ schemes, onDone }: { schemes: ChartScheme[]; onDone: (accounts: LedgerAccount[]) => void }) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const [schemeId, setSchemeId] = useState(schemes[0]?.id ?? EMPTY)
  const scheme = schemes.find(s => s.id === schemeId)
  const [picked, setPicked] = useState(() => suggestedOf(schemes[0]))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  function choose(id: string) {
    setSchemeId(id)
    setPicked(suggestedOf(schemes.find(s => s.id === id)))
  }

  function toggle(code: string) {
    setPicked(p => {
      const next = new Set(p)
      if (next.has(code)) next.delete(code)
      else next.add(code)
      return next
    })
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      // Sections in chart order.
      const sections = scheme ? scheme.headings.flatMap(h => h.sections.map(s => s.code)).filter(c => picked.has(c)) : []
      onDone(await setUpChart(token ?? '', schemeId, sections))
    } catch (err) {
      setError(apiErrorText(err) ?? t('chart.setUpFailed'))
      setSaving(false)
    }
  }

  return (
    <form onSubmit={submit} className="space-y-6">
      <fieldset className="space-y-2">
        <legend className="text-xs font-semibold caps-label text-ink-4 mb-2">{t('chart.startFrom')}</legend>
        {schemes.map(s => (
          <label key={s.id} className="flex items-start gap-2 rounded-xl border border-line bg-raised p-3 text-sm">
            <input type="radio" name="chart-scheme" checked={schemeId === s.id} onChange={() => choose(s.id)} className="mt-0.5" />
            <span>
              <span className="text-ink font-medium">{s.name} {s.version}</span>
              <span className="block text-xs text-ink-4">{t('chart.schemeHelp')}</span>
            </span>
          </label>
        ))}
        <label className="flex items-start gap-2 rounded-xl border border-line bg-raised p-3 text-sm">
          <input type="radio" name="chart-scheme" checked={schemeId === EMPTY} onChange={() => choose(EMPTY)} className="mt-0.5" />
          <span>
            <span className="text-ink font-medium">{t('chart.empty')}</span>
            <span className="block text-xs text-ink-4">{t('chart.emptyHelp')}</span>
          </span>
        </label>
      </fieldset>

      {scheme && (
        <div className="space-y-4">
          <p className="text-sm text-ink-3">{t('chart.sectionsIntro')}</p>
          {scheme.headings.map(h => (
            <fieldset key={h.code} className="rounded-xl border border-line p-4">
              <legend className="px-1 text-xs font-semibold text-ink">{h.name}</legend>
              <div className="grid gap-2 sm:grid-cols-2">
                {h.sections.map(s => (
                  <label key={s.code} className="flex items-start gap-2 text-sm text-ink-2">
                    <input type="checkbox" checked={picked.has(s.code)} onChange={() => toggle(s.code)} className="mt-0.5" />
                    <span>
                      {s.name}
                      <span className="block text-2xs text-ink-4">{t('chart.accounts', { count: s.accounts })}</span>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
          ))}
        </div>
      )}

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      <div className="flex items-center gap-3">
        <button
          type="submit" disabled={saving}
          className="px-4 py-2 rounded-lg bg-accent-solid text-white text-sm font-medium hover:bg-accent-solid-hover disabled:opacity-50"
        >
          {saving ? t('chart.settingUp') : t('chart.setUp')}
        </button>
        <p className="text-xs text-ink-4">{t('chart.once')}</p>
      </div>
    </form>
  )
}
