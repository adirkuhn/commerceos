import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Building2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import type { CompanyNameCandidate } from '../types'

const button = 'flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'

// CompanyNamesFromBilling is the shop's repair for customers stored without
// a company name although their billing address has one (a webshop buyer
// who filled in only the billing company): "Company name from billing
// company (n)" above the list, opening to the customers it would change
// (the dry run). The shop unticks any it should leave alone (a private
// buyer who gave an employer's name) and fills the rest. Their type stays
// as it is. Nothing shows while there are none.
export function CompanyNamesFromBilling({ load, fill, linkTo, reload, onFilled }: {
  load: () => Promise<CompanyNameCandidate[]>
  fill: (ids: string[]) => Promise<unknown>
  linkTo: (id: string) => string
  // reload: bump to read the candidates again (after the list changed).
  reload?: number
  onFilled: () => void
}) {
  const { t } = useTranslation(['customers', 'common'])
  const [candidates, setCandidates] = useState<CompanyNameCandidate[]>([])
  const [skipped, setSkipped] = useState<Set<string>>(new Set())
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [reads, setReads] = useState(0)

  useEffect(() => {
    let live = true
    load()
      .then(c => { if (live) { setCandidates(c); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('companyNames.failed')) })
    return () => { live = false }
  }, [load, reload, reads, t])

  if (candidates.length === 0 && !error) return null

  const chosen = candidates.filter(c => !skipped.has(c.id)).map(c => c.id)

  function toggle(id: string) {
    setSkipped(s => {
      const next = new Set(s)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  async function doFill() {
    setBusy(true)
    setError('')
    try {
      await fill(chosen)
      setReads(n => n + 1)
      onFilled()
    } catch (e) {
      setError(apiErrorText(e) ?? t('companyNames.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="border-b border-line bg-warning/5 px-5 py-2 text-xs shrink-0" aria-label={t('companyNames.title')}>
      <div className="flex flex-wrap items-center gap-2">
        <Building2 size={13} className="text-warning" />
        <span className="font-medium text-ink">{t('companyNames.titleCount', { count: candidates.length })}</span>
        <span className="text-ink-4">{t('companyNames.intro')}</span>
        {candidates.length > 0 && (
          <button type="button" onClick={() => setOpen(o => !o)} aria-expanded={open} className="ml-auto text-accent hover:underline">
            {open ? t('companyNames.hide') : t('companyNames.review')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="mt-1 text-danger">{error}</p>}
      {open && candidates.length > 0 && (
        <div className="mt-2 space-y-2">
          <p className="text-ink-4">{t('companyNames.typeStays')}</p>
          <div className="max-h-[40vh] overflow-auto rounded-md border border-line bg-raised">
            <table className="w-full">
              <thead className="sticky top-0 bg-sunken">
                <tr className="text-left text-ink-4">
                  <th className="w-8 px-2 py-1.5" />
                  <th className="px-2 py-1.5 font-medium">{t('common:fields.customer')}</th>
                  <th className="px-2 py-1.5 font-medium">{t('companyNames.colCompany')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line/60">
                {candidates.map(c => (
                  <tr key={c.id}>
                    <td className="px-2 py-1.5">
                      <input type="checkbox" aria-label={c.display_name || c.email || c.id} checked={!skipped.has(c.id)} onChange={() => toggle(c.id)} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Link to={linkTo(c.id)} className="text-ink hover:underline">{c.display_name || c.email || c.id}</Link>
                      {c.client_number && <span className="ml-1.5 text-2xs text-ink-4 tabular-nums">#{c.client_number}</span>}
                    </td>
                    <td className="px-2 py-1.5 text-ink-2">{c.billing_company}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="flex justify-end">
            <button type="button" className={button} disabled={busy || chosen.length === 0} onClick={doFill}>
              <Building2 size={12} /> {t('companyNames.fill', { count: chosen.length })}
            </button>
          </div>
        </div>
      )}
    </section>
  )
}
