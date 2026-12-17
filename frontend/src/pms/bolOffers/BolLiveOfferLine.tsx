import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import * as integrationsApi from '../../integrations/api'
import type { BolLiveOffer } from '../../integrations/types'
import { apiErrorText } from '../../api/apiErrorText'

// The offer's stock and prices as Bol has them now -- read from Bol when
// asked, not on every page view.
export function BolLiveOfferLine({ token, connectionId, listingId }: { token: string; connectionId: string; listingId: string }) {
  const { t } = useTranslation('pms')
  const [offer, setOffer] = useState<BolLiveOffer | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = async () => {
    setLoading(true)
    setError(null)
    try {
      setOffer(await integrationsApi.getBolListingOffer(token, connectionId, listingId))
    } catch (err) {
      setError(apiErrorText(err) ?? t('bol.offers.actionFailed'))
    } finally {
      setLoading(false)
    }
  }

  if (offer) {
    const prices = offer.prices.map(p => (p.quantity > 1 ? `${p.quantity}+: ` : '') + p.unit_price.toFixed(2)).join('; ')
    return (
      <span className="text-ink">
        {t('bol.offers.liveOffer', { stock: offer.stock_amount, prices: prices || '—' })}
        {offer.on_hold && <span className="text-warning"> · {t('bol.offers.onHold')}</span>}
      </span>
    )
  }
  return (
    <span>
      <button type="button" onClick={() => void load()} disabled={loading} className="text-accent font-medium hover:underline disabled:opacity-50">
        {loading ? t('bol.offers.working') : t('bol.offers.showOnBol')}
      </button>
      {error && <span className="text-danger"> {error}</span>}
    </span>
  )
}
