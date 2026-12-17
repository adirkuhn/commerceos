import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import * as integrationsApi from '../../integrations/api'
import type { BolOfferSearchMatch } from '../../integrations/types'
import { apiErrorText } from '../../api/apiErrorText'
import { EntityLink } from '../../entities/EntityLink'
import { inputClass } from '../BolContentFields'

const DIGITS = /^\d{8,14}$/

// Looks offers up on Bol by EAN (digits) or else by reference, to link one
// to this variant. Only an offer of this variant's EAN can be linked (the
// server checks it on Bol); an offer linked to another product shows it.
export function BolOfferSearch({ token, connectionId, ean, busy, onLink, onCancel }: {
  token: string
  connectionId: string
  ean: string
  busy: boolean
  onLink: (offerId: string) => void
  onCancel: () => void
}) {
  const { t } = useTranslation(['pms', 'common'])
  const [query, setQuery] = useState(ean)
  const [results, setResults] = useState<BolOfferSearchMatch[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const search = async () => {
    const q = query.trim()
    if (!q) return
    setLoading(true)
    setError(null)
    try {
      setResults(await integrationsApi.searchBolOffers(token, connectionId, DIGITS.test(q) ? { ean: q } : { reference: q }))
    } catch (err) {
      setError(apiErrorText(err) ?? t('bol.offers.actionFailed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="space-y-2">
      <form className="flex items-end gap-2" onSubmit={e => { e.preventDefault(); void search() }}>
        <div className="flex-1">
          <label htmlFor="bol-offer-search" className="block text-2xs font-medium text-ink-3 mb-1">{t('bol.offers.searchLabel')}</label>
          <input id="bol-offer-search" value={query} onChange={e => setQuery(e.target.value)} className={inputClass} />
        </div>
        <button type="submit" disabled={loading} className="px-2.5 py-2 rounded-lg text-2xs font-medium bg-fill text-ink-2 hover:bg-hover disabled:opacity-50">
          {loading ? t('bol.offers.working') : t('common:actions.search')}
        </button>
        <button type="button" onClick={onCancel} className="px-2.5 py-2 rounded-lg text-2xs font-medium text-ink-3 hover:bg-hover">
          {t('common:actions.cancel')}
        </button>
      </form>
      {error && <p className="text-danger">{error}</p>}
      {results && results.length === 0 && <p className="text-ink-4">{t('bol.offers.noOffers')}</p>}
      {results && results.length > 0 && (
        <ul className="space-y-1">
          {results.map(m => (
            <li key={m.offer.offer_id} className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="font-mono text-ink break-all">{m.offer.offer_id}</span>
              <span className="text-ink-3">{m.offer.ean}</span>
              <span className="text-ink-3">{t('bol.offers.liveOffer', { stock: m.offer.stock_amount, prices: m.offer.prices.map(p => p.unit_price.toFixed(2)).join('; ') || '—' })}</span>
              {m.linked_to ? (
                <span className="text-ink-4">
                  {t('bol.offers.linkedTo')}{' '}
                  <EntityLink type="product" id={m.linked_to.product_id} className="text-accent hover:underline">{m.linked_to.product_name || m.linked_to.product_id}</EntityLink>
                </span>
              ) : (
                <button type="button" disabled={busy || m.offer.ean !== ean} onClick={() => onLink(m.offer.offer_id)}
                  title={m.offer.ean !== ean ? t('bol.offers.otherEan') : undefined}
                  className="px-2.5 py-1 rounded-lg text-2xs font-medium bg-accent-solid text-white hover:bg-accent-solid-hover disabled:opacity-50">
                  {t('bol.offers.link')}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
