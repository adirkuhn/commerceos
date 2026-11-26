import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { listVatCodes } from './api'
import { formatRate } from './format'
import type { VatCode, VatCodeKind } from './types'

const KINDS: VatCodeKind[] = ['sales', 'purchase', 'journal']

// Settings > VAT codes (Invoices on): the rates document lines pick, by
// the documents they are for, with the boxes of the VAT return they
// report to. Seeded for the shop's country when Invoices was turned on.
export function VatCodesSection() {
  const { t, i18n } = useTranslation('settings')
  const { token } = useAuth()
  const [codes, setCodes] = useState<VatCode[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listVatCodes(token ?? '')
      .then(c => { if (live) setCodes(c) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('vatCodes.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('vatCodes.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{t('vatCodes.intro')}</p>
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {codes === null && !error && <p className="text-sm text-ink-4">{t('vatCodes.loading')}</p>}
      {codes?.length === 0 && <p className="text-sm text-ink-3">{t('vatCodes.none')}</p>}
      {codes && KINDS.map(kind => {
        const rows = codes.filter(c => c.kind === kind)
        if (rows.length === 0) return null
        const caption = t(`vatCodes.kind.${kind}`)
        return (
          <table key={kind} aria-label={caption} className="w-full text-sm bg-raised rounded-xl border border-line overflow-hidden">
            <caption className="text-left text-xs font-semibold caps-label text-ink-4 pb-2">{caption}</caption>
            <thead className="text-2xs text-ink-4 caps-label">
              <tr className="border-b border-line">
                <th scope="col" className="text-left font-medium px-4 py-2">{t('vatCodes.name')}</th>
                <th scope="col" className="text-right font-medium px-4 py-2 w-20">{t('vatCodes.rate')}</th>
                <th scope="col" className="text-left font-medium px-4 py-2 w-32">{t('vatCodes.boxes')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {rows.map(c => (
                <tr key={c.id} className={c.active ? undefined : 'text-ink-4'}>
                  <td className="px-4 py-2.5 text-ink">{c.name}</td>
                  <td className="px-4 py-2.5 text-right tabular-nums text-ink-2">{formatRate(c.rate_basis_points, i18n.language)}</td>
                  <td className="px-4 py-2.5 text-ink-3">{c.boxes.length > 0 ? c.boxes.join(', ') : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      })}
    </div>
  )
}
